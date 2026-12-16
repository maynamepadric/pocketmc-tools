// pocketmc-proxy (Linux): hesap yok, VPN yok, root yok. Adres + davet anahtarı -> 127.0.0.1:25566.
// Tek dosya, bağımlılıksız (statik). Her dağıtımda (glibc/musl) ve x86_64/arm64/arm/riscv64'te çalışır.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"pocketmc/tailside/tailbridge"
)

const version = "1.0.0"

type cfg struct {
	Addr string `json:"addr"`
	Key  string `json:"key"`
}

type state struct {
	mu    sync.Mutex
	phase string // idle busy ok fail
	msg   string
	port  int
	gen   int
	log   []string
}

var (
	st      = &state{phase: "idle", msg: "Bağlı değil"}
	dir     string
	lport   int
	cfgPath string
)

func say(f string, a ...any) {
	s := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(f, a...)
	st.mu.Lock()
	st.log = append(st.log, s)
	if len(st.log) > 2000 {
		st.log = st.log[len(st.log)-2000:]
	}
	st.mu.Unlock()
	fmt.Println(s)
}

func set(phase, msg string, port int) {
	st.mu.Lock()
	st.phase, st.msg, st.port = phase, msg, port
	st.mu.Unlock()
}

// Ağ arayüzlerini tsnet'e ver: bazı sistemlerde (Termux/Android, kısıtlı kapsayıcı) netlink okunamaz.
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
	hasLo := false
	for _, x := range out {
		if strings.HasPrefix(x.Name, "lo") {
			hasLo = true
		}
	}
	if !hasLo {
		out = append(out, ifc{Name: "lo", Index: 1, MTU: 65536, Addrs: []string{"127.0.0.1/8", "::1/128"}})
	}
	b, _ := json.Marshal(out)
	_ = tailbridge.SetInterfaces(string(b))
}

func status() (string, string) {
	var j struct {
		State string `json:"state"`
		Err   string `json:"err"`
	}
	_ = json.Unmarshal([]byte(tailbridge.Status()), &j)
	return j.State, j.Err
}

func connect(addr, key string) {
	st.mu.Lock()
	st.gen++
	g := st.gen
	st.mu.Unlock()
	cur := func() bool { st.mu.Lock(); defer st.mu.Unlock(); return g == st.gen }
	set("busy", "Bağlantı kuruluyor…", 0)
	go func() {
		defer func() {
			if r := recover(); r != nil && cur() {
				set("fail", fmt.Sprint("Bağlanılamadı: ", r), 0)
			}
		}()
		tailbridge.Stop()
		feedIfaces()
		tailbridge.SetAuthKey(key)
		h, _ := os.Hostname()
		var b strings.Builder
		for _, c := range strings.ToLower(h) {
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
				b.WriteRune(c)
			}
		}
		host := "pmp-" + b.String()
		if len(host) > 22 {
			host = host[:22]
		}
		if err := tailbridge.Start(filepath.Join(dir, "tsnet_state"), host); err != nil {
			set("fail", "Bağlanılamadı: "+err.Error(), 0)
			say("HATA: %v", err)
			return
		}
		say("Tailscale düğümü başlatıldı (%s)", host)
		ok, s, wiped := false, "", false
		for n := 1; cur() && n <= 60; n++ {
			time.Sleep(time.Second)
			s, _ = status()
			if s == "Running" {
				ok = true
				break
			}
			// "node nodekey ... already exists": eski cihaz kaydı çakışıyor -> temiz kayıtla bir kez yeniden dene
			if !wiped && n >= 3 && strings.Contains(tailbridge.Logs(), "already exists") {
				wiped = true
				say("Eski cihaz kaydı çakışıyor, temiz kayıtla yeniden deneniyor…")
				tailbridge.Stop()
				_ = os.RemoveAll(filepath.Join(dir, "tsnet_state"))
				feedIfaces()
				tailbridge.SetAuthKey(key)
				if err := tailbridge.Start(filepath.Join(dir, "tsnet_state"), host); err != nil {
					say("HATA: %v", err)
				}
				n = 0
				continue
			}
			if s == "NeedsLogin" && n >= 12 {
				break
			}
		}
		if !cur() {
			return
		}
		if !ok {
			why := "Sunucuya ulaşılamadı. İnternetini ve anahtarı kontrol et."
			if s == "NeedsLogin" {
				why = "Anahtar geçersiz ya da süresi dolmuş. Sunucu sahibinden yenisini iste."
			}
			tailbridge.Stop()
			set("fail", why, 0)
			say("BAŞARISIZ: %s", why)
			return
		}
		p, err := tailbridge.StartProxy(addr, lport)
		if err != nil {
			tailbridge.Stop()
			set("fail", "Yerel proxy açılamadı: "+err.Error(), 0)
			say("HATA: %v", err)
			return
		}
		say("Yerel proxy açık: 127.0.0.1:%d -> %s", p, addr)
		set("ok", "Bağlandı", int(p))
		last := true
		for cur() {
			time.Sleep(3 * time.Second)
			up := func() bool { x, _ := status(); return x == "Running" }()
			if up != last {
				last = up
				if up {
					set("ok", "Bağlandı", int(p))
				} else {
					set("busy", "Bağlantı yeniden kuruluyor…", int(p))
				}
			}
		}
	}()
}

func disconnect() {
	st.mu.Lock()
	st.gen++
	st.mu.Unlock()
	tailbridge.StopBridges()
	tailbridge.Stop()
	set("idle", "Bağlı değil", 0)
	say("Kesildi")
}

func load() cfg {
	var c cfg
	if b, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}
func save(c cfg) {
	_ = os.MkdirAll(filepath.Dir(cfgPath), 0o700)
	b, _ := json.Marshal(c)
	_ = os.WriteFile(cfgPath, b, 0o600)
}

const page = `<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>Pocket MC Proxy</title>
<style>body{margin:0;background:#0B0716;color:#F3ECFF;font:16px system-ui,sans-serif;display:flex;justify-content:center}
main{width:min(380px,92vw);padding:28px 0;text-align:center}.c{width:120px;height:120px;border-radius:50%;border:9px solid #9A8FB8;margin:8px auto;display:flex;align-items:center;justify-content:center;font-size:40px;color:#9A8FB8}
input{width:100%;box-sizing:border-box;background:#140C26;color:#F3ECFF;border:0;border-radius:8px;padding:12px;margin:4px 0 12px;font-size:16px}
label{display:block;text-align:left;color:#9A8FB8;font-size:13px}button{background:#F2C14E;color:#1A1000;border:0;border-radius:8px;padding:12px;font-weight:700;font-size:16px;width:49%}
button.s{background:#140C26;color:#F3ECFF;font-weight:400}.a{background:#140C26;border-radius:10px;padding:12px;margin:10px 0}.a b{color:#F2C14E;font:700 20px monospace;display:block}
h1{font-size:22px;margin:6px}#m{color:#9A8FB8;font-size:14px;min-height:20px;margin-bottom:8px}.f{color:#F2C14E;font:900 26px system-ui;margin-top:24px}</style>
<main><div class=c id=c>●</div><h1 id=t>Bağlı değil</h1><div id=m></div>
<label>Sunucu adresi</label><input id=a value="%ADDR%"><label>Davet anahtarı</label><input id=k type=password value="%KEY%">
<div class=a>Minecraft'ta bu adrese bağlan<b id=p>127.0.0.1:%PORT%</b><button class=s style=width:auto onclick="navigator.clipboard&&navigator.clipboard.writeText(p.textContent);this.textContent='Kopyalandı ✓'">Kopyala</button></div>
<button onclick="go()">Bağlan</button> <button class=s onclick="fetch('/stop',{method:'POST'})">Kes</button>
<div class=f>PROXY</div></main>
<script>const C={idle:['#9A8FB8','Bağlı değil'],busy:['#FFB020','Bağlantı kuruluyor…'],ok:['#56D68A','Bağlandı ✓'],fail:['#FF5C6C','Bağlanılamadı ✗']};
function go(){fetch('/go',{method:'POST',body:JSON.stringify({addr:a.value,key:k.value})})}
async function tick(){try{const s=await (await fetch('/s')).json();const x=C[s.phase];c.style.borderColor=c.style.color=x[0];t.textContent=x[1];m.textContent=s.phase=='idle'?'':s.msg;p.textContent='127.0.0.1:'+(s.port||%PORT%)}catch(e){}setTimeout(tick,700)}tick()</script>`

func web(listen string, c cfg) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		cc := load()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		rep := strings.NewReplacer("%ADDR%", htmlEsc(cc.Addr), "%KEY%", htmlEsc(cc.Key), "%PORT%", fmt.Sprint(lport))
		fmt.Fprint(w, rep.Replace(page))
	})
	mux.HandleFunc("/s", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"phase": st.phase, "msg": st.msg, "port": st.port})
	})
	mux.HandleFunc("/go", func(w http.ResponseWriter, r *http.Request) {
		var x cfg
		_ = json.NewDecoder(r.Body).Decode(&x)
		x.Addr, x.Key = strings.TrimSpace(x.Addr), strings.TrimSpace(x.Key)
		if x.Addr == "" || x.Key == "" {
			set("fail", "Adres ve anahtar boş olamaz.", 0)
			return
		}
		save(x)
		connect(x.Addr, x.Key)
	})
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) { disconnect() })
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		say("Web arayüzü açılamadı (%v). Komut satırı yine çalışır.", err)
		return
	}
	say("Arayüz: http://%s", ln.Addr())
	go func() { _ = http.Serve(ln, mux) }()
}

func htmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func main() {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.TempDir()
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	def := filepath.Join(xdg, "pocketmc-proxy")
	addr := flag.String("addr", "", "sunucu adresi (host adresi:port)")
	key := flag.String("key", "", "davet anahtarı (boşsa kayıtlı olan ya da sorulur)")
	port := flag.Int("port", 25566, "yerel proxy portu")
	d := flag.String("dir", def, "veri klasörü")
	ui := flag.String("web", "127.0.0.1:8765", "web arayüzü adresi (kapatmak için: off)")
	ver := flag.Bool("version", false, "sürümü yaz")
	flag.Parse()
	if *ver {
		fmt.Println("pocketmc-proxy", version, runtime.GOOS+"/"+runtime.GOARCH)
		return
	}
	dir, lport = *d, *port
	_ = os.MkdirAll(dir, 0o700)
	cfgPath = filepath.Join(dir, "config.json")
	c := load()
	if *addr != "" {
		c.Addr = *addr
	}
	if *key != "" {
		c.Key = *key
	}
	if *ui != "off" {
		web(*ui, c)
	}
	// Komut satırında verilmişse hemen bağlan; yoksa terminaldeysek sor; değilse web arayüzünü bekle.
	if c.Addr == "" || c.Key == "" {
		if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 && *ui == "off" {
			rd := bufio.NewReader(os.Stdin)
			fmt.Print("Sunucu adresi: ")
			c.Addr, _ = rd.ReadString('\n')
			fmt.Print("Davet anahtarı: ")
			c.Key, _ = rd.ReadString('\n')
			c.Addr, c.Key = strings.TrimSpace(c.Addr), strings.TrimSpace(c.Key)
		}
	}
	if c.Addr != "" && c.Key != "" {
		save(c)
		connect(c.Addr, c.Key)
	} else {
		say("Adres/anahtar yok: arayüzden gir ya da -addr ve -key ver.")
	}
	last := ""
	go func() {
		for {
			time.Sleep(time.Second)
			st.mu.Lock()
			p, m, pt := st.phase, st.msg, st.port
			st.mu.Unlock()
			if p+m != last {
				last = p + m
				if p == "ok" {
					fmt.Printf("\n>>> BAĞLANDI ✓  Minecraft'ta bu adrese bağlan: 127.0.0.1:%d\n\n", pt)
				}
			}
		}
	}()
	sg := make(chan os.Signal, 1)
	signal.Notify(sg, os.Interrupt, syscall.SIGTERM)
	<-sg
	disconnect()
}
