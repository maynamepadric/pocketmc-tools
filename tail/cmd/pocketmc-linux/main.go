// pocketmc (Linux): Pocket MC J sunucusunu her Linux'ta (glibc/musl, x86_64/arm64) çalıştıran tek dosya + tarayıcı arayüzü.
// Root/Docker/Java kurulumu gerekmez: Java'yı, Fabric'i ve modları kendisi indirir. Tailscale (tsnet) uzak erişim dahili.
package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"pocketmc/tailside/tailbridge"
)

const version = "0.1.0"

type Config struct {
	MC     string `json:"mc"`
	RAM    int    `json:"ram"`
	Port   int    `json:"port"`
	Player string `json:"player"`
	Mods   bool   `json:"mods"`
	TSKey  string `json:"ts_key"`
	TSOn   bool   `json:"ts_on"`
}

type Task struct {
	Name string  `json:"name"`
	Pct  float64 `json:"pct"`
	Err  string  `json:"err"`
	Busy bool    `json:"busy"`
}

var (
	dataDir string
	srvDir  string
	mu      sync.Mutex
	cfg     = Config{RAM: 1536, Port: 25565, Mods: true}
	task    Task
	status  = "Kapalı"
	proc    *exec.Cmd
	stdin   io.WriteCloser
	logBuf  []string
	subs    = map[chan string]bool{}
	tsOn    bool
	tsHost  bool
	token   string
)

// ---------- günlük / konsol ----------
func addLog(s string) {
	s = strings.TrimRight(s, "\r\n")
	mu.Lock()
	logBuf = append(logBuf, s)
	if len(logBuf) > 3000 {
		logBuf = logBuf[len(logBuf)-3000:]
	}
	for c := range subs {
		select {
		case c <- s:
		default:
		}
	}
	mu.Unlock()
}

func setStatus(s string) { mu.Lock(); status = s; mu.Unlock() }
func setTask(name string, pct float64) {
	mu.Lock()
	task.Name, task.Pct, task.Busy, task.Err = name, pct, true, ""
	mu.Unlock()
}
func endTask(err error) {
	mu.Lock()
	task.Busy = false
	if err != nil {
		task.Err = err.Error()
	} else {
		task.Name, task.Pct = "Hazır", 1
	}
	mu.Unlock()
}

// ---------- yapılandırma ----------
func loadCfg() {
	if b, err := os.ReadFile(filepath.Join(dataDir, "config.json")); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.RAM < 512 {
		cfg.RAM = 1536
	}
	if cfg.Port == 0 {
		cfg.Port = 25565
	}
}
func saveCfg() {
	mu.Lock()
	b, _ := json.Marshal(cfg)
	mu.Unlock()
	_ = os.WriteFile(filepath.Join(dataDir, "config.json"), b, 0o600)
}

// ---------- ağ yardımcıları ----------
var hc = &http.Client{Timeout: 0}

func getJSON(u string, v any) error {
	c := &http.Client{Timeout: 60 * time.Second}
	r, err := c.Get(u)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d", u, r.StatusCode)
	}
	return json.NewDecoder(r.Body).Decode(v)
}

func download(u, dest string, on func(float64)) error {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "PocketMC-Linux/"+version)
	r, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("indirme hatası: HTTP %d (%s)", r.StatusCode, u)
	}
	_ = os.MkdirAll(filepath.Dir(dest), 0o755)
	f, err := os.Create(dest + ".part")
	if err != nil {
		return err
	}
	var done int64
	buf := make([]byte, 64<<10)
	for {
		n, e := r.Body.Read(buf)
		if n > 0 {
			if _, we := f.Write(buf[:n]); we != nil {
				f.Close()
				return we
			}
			done += int64(n)
			if on != nil && r.ContentLength > 0 {
				on(float64(done) / float64(r.ContentLength))
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			f.Close()
			return e
		}
	}
	f.Close()
	return os.Rename(dest+".part", dest)
}

func isMusl() bool {
	m, _ := filepath.Glob("/lib/ld-musl-*")
	m2, _ := filepath.Glob("/usr/lib/ld-musl-*")
	return len(m)+len(m2) > 0
}

func untarGz(path, dest string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		parts := strings.SplitN(h.Name, "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		p := filepath.Join(dest, filepath.Clean("/"+parts[1]))
		switch h.Typeflag {
		case tar.TypeDir:
			_ = os.MkdirAll(p, 0o755)
		case tar.TypeSymlink:
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.Remove(p)
			_ = os.Symlink(h.Linkname, p)
		case tar.TypeReg:
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			o, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, h.FileInfo().Mode()|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(o, tr)
			o.Close()
			if err != nil {
				return err
			}
		}
	}
}

// ---------- kurulum ----------
func javaMajor(mc string) int {
	var man struct {
		Versions []struct{ ID, URL string } `json:"versions"`
	}
	if getJSON("https://piston-meta.mojang.com/mc/game/version_manifest_v2.json", &man) != nil {
		return 21
	}
	for _, v := range man.Versions {
		if v.ID == mc {
			var vj struct {
				JavaVersion struct {
					Major int `json:"majorVersion"`
				} `json:"javaVersion"`
			}
			if getJSON(v.URL, &vj) == nil && vj.JavaVersion.Major > 0 {
				return vj.JavaVersion.Major
			}
		}
	}
	return 21
}

func javaBin(major int) string {
	p := filepath.Join(dataDir, fmt.Sprintf("jre-%d", major), "bin", "java")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	// Yedek: sisteme kurulu Java (Alpine: apk add openjdk21-jre-headless) yeterince yeniyse onu kullan.
	if sp, err := exec.LookPath("java"); err == nil && sysJavaMajor(sp) >= major {
		return sp
	}
	return p
}

func sysJavaMajor(path string) int {
	out, err := exec.Command(path, "-version").CombinedOutput()
	if err != nil {
		return 0
	}
	i := strings.Index(string(out), `version "`)
	if i < 0 {
		return 0
	}
	var a, b int
	fmt.Sscanf(string(out)[i+9:], "%d.%d", &a, &b)
	if a == 1 {
		return b
	}
	return a
}

func ensureJre(major int) error {
	if _, err := os.Stat(javaBin(major)); err == nil {
		return nil
	}
	arch := map[string]string{"amd64": "x64", "arm64": "aarch64"}[runtime.GOARCH]
	if arch == "" {
		return fmt.Errorf("bu işlemci (%s) için hazır Java yok; sisteme Java %d kurup `java` komutunu PATH'e koyun", runtime.GOARCH, major)
	}
	osn := "linux"
	if isMusl() {
		osn = "alpine-linux"
	}
	u := fmt.Sprintf("https://api.adoptium.net/v3/binary/latest/%d/ga/%s/%s/jre/hotspot/normal/eclipse", major, osn, arch)
	setTask(fmt.Sprintf("Java %d indiriliyor", major), 0.02)
	tmp := filepath.Join(dataDir, "jre.tar.gz")
	if err := download(u, tmp, func(p float64) { setTask(fmt.Sprintf("Java %d indiriliyor", major), 0.02+0.28*p) }); err != nil {
		if osn == "alpine-linux" {
			return fmt.Errorf("%v\nAlpine icin hazir Java bulunamadi. Su komutla kurup tekrar deneyin: apk add openjdk%d-jre-headless", err, major)
		}
		return err
	}
	setTask("Java çıkarılıyor", 0.30)
	d := filepath.Join(dataDir, fmt.Sprintf("jre-%d", major))
	_ = os.RemoveAll(d)
	if err := untarGz(tmp, d); err != nil {
		_ = os.RemoveAll(d)
		return err
	}
	_ = os.Remove(tmp)
	return nil
}

func modrinth(slug, mc, modsDir string) error {
	var arr []struct {
		Type  string `json:"version_type"`
		Files []struct {
			URL     string            `json:"url"`
			Name    string            `json:"filename"`
			Primary bool              `json:"primary"`
			Hashes  map[string]string `json:"hashes"`
		} `json:"files"`
	}
	u := "https://api.modrinth.com/v2/project/" + slug + "/version?loaders=" + url.QueryEscape(`["fabric"]`) + "&game_versions=" + url.QueryEscape(`["`+mc+`"]`)
	if err := getJSON(u, &arr); err != nil {
		return err
	}
	if len(arr) == 0 {
		addLog("[Kurulum] " + slug + ": " + mc + " için sürüm yok, atlandı")
		return nil
	}
	v := arr[0]
	for _, o := range arr {
		if o.Type == "release" {
			v = o
			break
		}
	}
	if len(v.Files) == 0 {
		return nil
	}
	f := v.Files[0]
	for _, o := range v.Files {
		if o.Primary {
			f = o
			break
		}
	}
	dest := filepath.Join(modsDir, filepath.Base(f.Name))
	if err := download(f.URL, dest, nil); err != nil {
		return err
	}
	if want := f.Hashes["sha1"]; want != "" {
		b, _ := os.ReadFile(dest)
		s := sha1.Sum(b)
		if hex.EncodeToString(s[:]) != strings.ToLower(want) {
			_ = os.Remove(dest)
			return fmt.Errorf("sha1 uyuşmuyor: %s", f.Name)
		}
	}
	addLog("[Kurulum] Mod kuruldu: " + f.Name)
	return nil
}

func offlineUUID(name string) string {
	h := md5.Sum([]byte("OfflinePlayer:" + name))
	h[6] = h[6]&0x0f | 0x30
	h[8] = h[8]&0x3f | 0x80
	x := hex.EncodeToString(h[:])
	return x[0:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:]
}

func writeProps(path string, set map[string]string) {
	var lines []string
	if b, err := os.ReadFile(path); err == nil {
		lines = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}
	seen := map[string]bool{}
	for i, l := range lines {
		if k, _, ok := strings.Cut(l, "="); ok && !strings.HasPrefix(l, "#") {
			if v, has := set[k]; has {
				lines[i] = k + "=" + v
				seen[k] = true
			}
		}
	}
	for k, v := range set {
		if !seen[k] {
			lines = append(lines, k+"="+v)
		}
	}
	_ = os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func runLogged(cmd *exec.Cmd, prefix string, limit time.Duration) error {
	cmd.Stderr = nil
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			addLog(prefix + sc.Text())
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		return e
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		return fmt.Errorf("zaman aşımı")
	}
}

func install(mc, player string, mods bool) {
	var err error
	defer func() { endTask(err) }()
	setTask("Hazırlanıyor", 0.01)
	_ = os.MkdirAll(srvDir, 0o755)
	_ = os.Remove(filepath.Join(srvDir, ".installed"))
	major := javaMajor(mc)
	if err = ensureJre(major); err != nil {
		addLog("[Kurulum] HATA: " + err.Error())
		return
	}
	setTask("Fabric sürümü aranıyor", 0.32)
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err = getJSON("https://meta.fabricmc.net/v2/versions/loader/"+mc, &loaders); err != nil || len(loaders) == 0 {
		if err == nil {
			err = fmt.Errorf("Fabric, Minecraft %s için bulunamadı", mc)
		}
		return
	}
	lv := loaders[0].Loader.Version
	for _, l := range loaders {
		if l.Loader.Stable {
			lv = l.Loader.Version
			break
		}
	}
	var insts []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err = getJSON("https://meta.fabricmc.net/v2/versions/installer", &insts); err != nil || len(insts) == 0 {
		if err == nil {
			err = fmt.Errorf("Fabric yükleyici listesi boş")
		}
		return
	}
	iv := insts[0].Version
	for _, i := range insts {
		if i.Stable {
			iv = i.Version
			break
		}
	}
	if err = download(fmt.Sprintf("https://meta.fabricmc.net/v2/versions/loader/%s/%s/%s/server/jar", mc, lv, iv), filepath.Join(srvDir, "fabric-server.jar"),
		func(p float64) { setTask("Fabric sunucusu indiriliyor", 0.34+0.16*p) }); err != nil {
		return
	}
	if mods {
		md := filepath.Join(srvDir, "mods")
		_ = os.MkdirAll(md, 0o755)
		all := []string{"fabric-api", "lithium", "ferrite-core", "krypton", "scalablelux"}
		for i, s := range all {
			setTask("Mod indiriliyor: "+s, 0.50+0.20*float64(i)/float64(len(all)))
			if e := modrinth(s, mc, md); e != nil {
				addLog("[Kurulum] " + s + " indirilemedi: " + e.Error())
			}
		}
	}
	setTask("Ayarlar yazılıyor", 0.72)
	_ = os.WriteFile(filepath.Join(srvDir, "eula.txt"), []byte("eula=true\n"), 0o644)
	writeProps(filepath.Join(srvDir, "server.properties"), map[string]string{
		"online-mode": "false", "white-list": "true", "view-distance": "8", "simulation-distance": "6",
		"motd": "PocketMC Linux", "server-port": fmt.Sprint(cfg.Port),
	})
	if player != "" {
		wl, _ := json.MarshalIndent([]map[string]string{{"uuid": offlineUUID(player), "name": player}}, "", "  ")
		_ = os.WriteFile(filepath.Join(srvDir, "whitelist.json"), wl, 0o644)
	}
	// Oyun dosyaları + kitaplıklar şimdi insin (ilk BAŞLAT'ta bekleme/hata olmasın)
	setTask("Oyun dosyaları indiriliyor (Mojang, birkaç dakika)", 0.75)
	stop := make(chan bool)
	go func() {
		t0 := time.Now()
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
				setTask("Oyun dosyaları indiriliyor (Mojang, birkaç dakika)", 0.75+0.23*minf(float64(time.Since(t0))/float64(2*time.Minute), 1))
			}
		}
	}()
	cmd := exec.Command(javaBin(major), "-Xmx768M", "-jar", "fabric-server.jar", "--initSettings", "nogui")
	cmd.Dir = srvDir
	if e := runLogged(cmd, "[İndirme] ", 10*time.Minute); e != nil {
		addLog("[Kurulum] Önceden indirme: " + e.Error() + " (ilk BAŞLAT'ta devam eder)")
	}
	close(stop)
	_ = os.WriteFile(filepath.Join(srvDir, ".installed"), []byte(fmt.Sprintf("%s\n%d\n", mc, major)), 0o644)
	mu.Lock()
	cfg.MC = mc
	if player != "" {
		cfg.Player = player
	}
	cfg.Mods = mods
	mu.Unlock()
	saveCfg()
	addLog("[Kurulum] Tamam: Minecraft " + mc)
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func installed() (string, int) {
	b, err := os.ReadFile(filepath.Join(srvDir, ".installed"))
	if err != nil {
		return "", 0
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return "", 0
	}
	var m int
	fmt.Sscan(f[1], &m)
	return f[0], m
}

// ---------- sunucu ----------
func startServer() error {
	mu.Lock()
	if proc != nil {
		mu.Unlock()
		return fmt.Errorf("sunucu zaten çalışıyor")
	}
	ram := cfg.RAM
	mu.Unlock()
	_, major := installed()
	if major == 0 {
		return fmt.Errorf("önce kurulum yapın")
	}
	// Eksik varsa indir (Java silinmişse vb.)
	if _, err := os.Stat(javaBin(major)); err != nil {
		setTask("Eksik Java indiriliyor", 0.01)
		err := ensureJre(major)
		endTask(err)
		if err != nil {
			return err
		}
	}
	cmd := exec.Command(javaBin(major), "-Xms256M", fmt.Sprintf("-Xmx%dM", ram), "-XX:+UseG1GC", "-XX:+DisableExplicitGC",
		"-XX:MaxGCPauseMillis=200", "-jar", "fabric-server.jar", "nogui")
	cmd.Dir = srvDir
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	mu.Lock()
	proc, stdin, status = cmd, in, "Başlıyor…"
	mu.Unlock()
	addLog("[PocketMC] Sunucu başlatılıyor (-Xmx" + fmt.Sprint(ram) + "M)")
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			l := sc.Text()
			addLog(l)
			if strings.Contains(l, "Done (") && strings.Contains(l, "For help") {
				setStatus("Çalışıyor")
			}
			if strings.Contains(l, "Stopping the server") || strings.Contains(l, "Stopping server") {
				setStatus("Kapanıyor…")
			}
		}
	}()
	go func() {
		err := cmd.Wait()
		mu.Lock()
		proc, stdin, status = nil, nil, "Kapalı"
		mu.Unlock()
		addLog(fmt.Sprintf("[PocketMC] Sunucu durdu (%v)", err))
	}()
	return nil
}

func sendCmd(c string) {
	mu.Lock()
	w := stdin
	mu.Unlock()
	if w != nil {
		_, _ = io.WriteString(w, c+"\n")
	}
}

func stopServer() {
	mu.Lock()
	p := proc
	mu.Unlock()
	if p == nil {
		return
	}
	sendCmd("stop")
	go func() {
		time.Sleep(60 * time.Second)
		mu.Lock()
		still := proc == p
		mu.Unlock()
		if still {
			_ = p.Process.Kill()
		}
	}()
}

// ---------- Tailscale (isteğe bağlı uzak erişim) ----------
func feedIfaces() {
	type ifc struct {
		Name  string   `json:"name"`
		Index int      `json:"index"`
		MTU   int      `json:"mtu"`
		Addrs []string `json:"addrs"`
	}
	var out []ifc
	if l, err := net.Interfaces(); err == nil {
		for _, i := range l {
			if i.Flags&net.FlagUp == 0 {
				continue
			}
			x := ifc{Name: i.Name, Index: i.Index, MTU: i.MTU}
			if as, err := i.Addrs(); err == nil {
				for _, a := range as {
					x.Addrs = append(x.Addrs, a.String())
				}
			}
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		x := ifc{Name: "wlan0", Index: 2, MTU: 1500}
		if as, err := net.InterfaceAddrs(); err == nil {
			for _, a := range as {
				x.Addrs = append(x.Addrs, a.String())
			}
		}
		out = append(out, x)
	}
	out = append(out, ifc{Name: "lo", Index: 1, MTU: 65536, Addrs: []string{"127.0.0.1/8", "::1/128"}})
	b, _ := json.Marshal(out)
	_ = tailbridge.SetInterfaces(string(b))
}

type tsInfo struct {
	State string `json:"state"`
	IP    string `json:"ip"`
	Err   string `json:"err"`
}

func tsStatus() tsInfo {
	var j tsInfo
	_ = json.Unmarshal([]byte(tailbridge.Status()), &j)
	return j
}

func tsWatch() {
	for {
		time.Sleep(3 * time.Second)
		mu.Lock()
		on, key, port, st := cfg.TSOn, cfg.TSKey, cfg.Port, status
		mu.Unlock()
		srvUp := st == "Çalışıyor" || st == "Başlıyor…"
		if on && key != "" && srvUp && !tsOn {
			feedIfaces()
			tailbridge.SetAuthKey(key)
			h, _ := os.Hostname()
			if err := tailbridge.Start(filepath.Join(dataDir, "tsnet_state"), "pmc-"+sanitize(h)); err != nil {
				addLog("[Tailscale] HATA: " + err.Error())
			} else {
				addLog("[Tailscale] Düğüm başlatıldı")
				tsOn = true
			}
		}
		if tsOn && !tsHost && tsStatus().State == "Running" {
			if err := tailbridge.StartHost(port, port); err != nil {
				addLog("[Tailscale] Köprü HATA: " + err.Error())
			} else {
				tsHost = true
				addLog(fmt.Sprintf("[Tailscale] Uzak erişim açık: %s:%d", tsStatus().IP, port))
			}
		}
		if !srvUp && (tsOn || tsHost) {
			tailbridge.StopBridges()
			tailbridge.Stop()
			tsOn, tsHost = false, false
			addLog("[Tailscale] Sunucu kapandı, uzak erişim kapatıldı")
		}
	}
}

func sanitize(h string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(h) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		}
	}
	s := b.String()
	if len(s) > 20 {
		s = s[:20]
	}
	return s
}

func localIPs() []string {
	var r []string
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			r = append(r, n.IP.String())
		}
	}
	return r
}

// ---------- web ----------
func auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			if r.URL.Query().Get("t") == token {
				http.SetCookie(w, &http.Cookie{Name: "pt", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			} else if c, err := r.Cookie("pt"); err != nil || c.Value != token {
				http.Error(w, "yetkisiz: adresin sonuna ?t=ANAHTAR ekleyin", 401)
				return
			}
		}
		h(w, r)
	}
}

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func web(listen string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	}))
	mux.HandleFunc("/api/state", auth(func(w http.ResponseWriter, r *http.Request) {
		mc, _ := installed()
		mu.Lock()
		out := map[string]any{"version": version, "arch": runtime.GOARCH, "mc": mc, "status": status, "task": task, "ram": cfg.RAM,
			"port": cfg.Port, "player": cfg.Player, "mods": cfg.Mods, "tsOn": cfg.TSOn, "hasKey": cfg.TSKey != "", "ips": localIPs()}
		mu.Unlock()
		if tsOn {
			out["ts"] = tsStatus()
			out["tsHost"] = tsHost
		}
		jsonOut(w, out)
	}))
	mux.HandleFunc("/api/versions", auth(func(w http.ResponseWriter, r *http.Request) {
		var gv []struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		}
		if err := getJSON("https://meta.fabricmc.net/v2/versions/game", &gv); err != nil {
			jsonOut(w, []string{})
			return
		}
		var out []string
		for _, g := range gv {
			if g.Stable && len(out) < 15 {
				out = append(out, g.Version)
			}
		}
		jsonOut(w, out)
	}))
	post := func(f func(r *http.Request) any) http.HandlerFunc {
		return auth(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				http.Error(w, "POST gerekli", 405)
				return
			}
			jsonOut(w, f(r))
		})
	}
	mux.HandleFunc("/api/install", post(func(r *http.Request) any {
		var x struct {
			MC, Player string
			Mods       bool
		}
		_ = json.NewDecoder(r.Body).Decode(&x)
		mu.Lock()
		busy, running := task.Busy, proc != nil
		mu.Unlock()
		if busy || running {
			return map[string]any{"err": "Meşgul: sunucu çalışıyorsa önce durdurun"}
		}
		if x.MC == "" {
			return map[string]any{"err": "Sürüm seçin"}
		}
		x.Player = strings.TrimSpace(x.Player)
		go install(x.MC, x.Player, x.Mods)
		return map[string]any{"ok": true}
	}))
	mux.HandleFunc("/api/start", post(func(r *http.Request) any {
		if err := startServer(); err != nil {
			return map[string]any{"err": err.Error()}
		}
		return map[string]any{"ok": true}
	}))
	mux.HandleFunc("/api/stop", post(func(r *http.Request) any { stopServer(); return map[string]any{"ok": true} }))
	mux.HandleFunc("/api/cmd", post(func(r *http.Request) any {
		var x struct{ Cmd string }
		_ = json.NewDecoder(r.Body).Decode(&x)
		if c := strings.TrimSpace(x.Cmd); c != "" {
			addLog("> " + c)
			sendCmd(c)
		}
		return map[string]any{"ok": true}
	}))
	mux.HandleFunc("/api/cfg", post(func(r *http.Request) any {
		var x struct {
			RAM   int    `json:"ram"`
			TSKey string `json:"ts_key"`
			TSOn  *bool  `json:"ts_on"`
		}
		_ = json.NewDecoder(r.Body).Decode(&x)
		mu.Lock()
		if x.RAM >= 512 {
			cfg.RAM = x.RAM
		}
		if x.TSKey != "" {
			cfg.TSKey = strings.TrimSpace(x.TSKey)
		}
		if x.TSOn != nil {
			cfg.TSOn = *x.TSOn
		}
		mu.Unlock()
		saveCfg()
		return map[string]any{"ok": true}
	}))
	mux.HandleFunc("/api/log", auth(func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		c := make(chan string, 256)
		mu.Lock()
		back := append([]string(nil), logBuf...)
		subs[c] = true
		mu.Unlock()
		defer func() { mu.Lock(); delete(subs, c); mu.Unlock() }()
		if len(back) > 300 {
			back = back[len(back)-300:]
		}
		for _, l := range back {
			b, _ := json.Marshal(l)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fl.Flush()
		for {
			select {
			case l := <-c:
				b, _ := json.Marshal(l)
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Second):
				fmt.Fprint(w, ": ping\n\n")
				fl.Flush()
			}
		}
	}))
	mux.HandleFunc("/api/export", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=pocketmc-gunluk.txt")
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(w, "Pocket MC Linux %s %s/%s\nDurum: %s\n%s\n", version, runtime.GOOS, runtime.GOARCH, status, strings.Repeat("-", 40))
		for _, l := range logBuf {
			fmt.Fprintln(w, l)
		}
	}))
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		fmt.Println("Arayüz açılamadı:", err)
		os.Exit(1)
	}
	fmt.Printf("Pocket MC arayüzü: http://%s\n", ln.Addr())
	go func() { _ = http.Serve(ln, mux) }()
}

func main() {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.TempDir()
	}
	xdg := os.Getenv("XDG_DATA_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".local", "share")
	}
	d := flag.String("dir", filepath.Join(xdg, "pocketmc"), "veri klasörü")
	listen := flag.String("listen", "127.0.0.1:8080", "arayüz adresi (başka cihazdan erişmek için 0.0.0.0:8080 ve -token kullanın)")
	tk := flag.String("token", "", "arayüz erişim anahtarı (dışarıya açarken ZORUNLU olmalı)")
	ver := flag.Bool("version", false, "sürümü yaz")
	flag.Parse()
	if *ver {
		fmt.Println("pocketmc", version, runtime.GOOS+"/"+runtime.GOARCH)
		return
	}
	if !strings.HasPrefix(*listen, "127.") && !strings.HasPrefix(*listen, "localhost") && *tk == "" {
		fmt.Println("Güvenlik: dışarıya açmak için -token ANAHTAR verin.")
		os.Exit(1)
	}
	dataDir, token = *d, *tk
	srvDir = filepath.Join(dataDir, "server")
	_ = os.MkdirAll(dataDir, 0o700)
	loadCfg()
	web(*listen)
	go tsWatch()
	sg := make(chan os.Signal, 1)
	signal.Notify(sg, os.Interrupt, syscall.SIGTERM)
	<-sg
	stopServer()
	for i := 0; i < 60; i++ {
		mu.Lock()
		p := proc
		mu.Unlock()
		if p == nil {
			break
		}
		time.Sleep(time.Second)
	}
}
