// Package tailbridge: Pocket MC için tsnet (Tailscale kullanıcı alanı) köprüsü. Deneme sürümü.
// gomobile ile Android AAR'a, normal go build ile Windows yan programına çevrilebilir. Yalnızca basit türler dışa açılır.
package tailbridge

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"tailscale.com/net/netmon"
	"tailscale.com/tsnet"
)

var (
	mu      sync.Mutex
	srv     *tsnet.Server
	hostLn  net.Listener
	proxyLn net.Listener
	logs    []string

	ifaceList []ifaceJSON
	ifaceReg  bool
	starting  bool
)

type ifaceJSON struct {
	Name  string   `json:"name"`
	Index int      `json:"index"`
	MTU   int      `json:"mtu"`
	Addrs []string `json:"addrs"`
}

// SetInterfaces: Android 11+ uygulamaların ağ arayüzü listesini (netlink) okumasını engeller.
// Kotlin tarafı ConnectivityManager'dan listeyi JSON olarak verir; tsnet bunu kullanır.
// Start'tan ÖNCE ve ağ değişince tekrar çağrılmalıdır.
func SetInterfaces(js string) error {
	var l []ifaceJSON
	if err := json.Unmarshal([]byte(js), &l); err != nil {
		return err
	}
	mu.Lock()
	ifaceList = l
	reg := ifaceReg
	ifaceReg = true
	mu.Unlock()
	if !reg {
		netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
			mu.Lock()
			cur := append([]ifaceJSON(nil), ifaceList...)
			mu.Unlock()
			var out []netmon.Interface
			for _, x := range cur {
				fl := net.FlagUp | net.FlagMulticast
				if strings.HasPrefix(x.Name, "lo") {
					fl |= net.FlagLoopback
				} else {
					fl |= net.FlagBroadcast
				}
				ni := &net.Interface{Index: x.Index, MTU: x.MTU, Name: x.Name, Flags: fl}
				addrs := []net.Addr{}
				for _, a := range x.Addrs {
					ip, ipn, err := net.ParseCIDR(a)
					if err == nil {
						addrs = append(addrs, &net.IPNet{IP: ip, Mask: ipn.Mask})
					}
				}
				out = append(out, netmon.Interface{Interface: ni, AltAddrs: addrs})
			}
			return out, nil
		})
	}
	return nil
}

func logf(format string, a ...any) {
	mu.Lock()
	defer mu.Unlock()
	logs = append(logs, time.Now().Format("15:04:05 ")+fmt.Sprintf(format, a...))
	if len(logs) > 300 {
		logs = logs[len(logs)-300:]
	}
}

// SetCrashFile: Go çökerse (panic / fatal) iz kaydını bu dosyaya yazar; uygulama sonraki açılışta okuyup gösterir.
func SetCrashFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	debug.SetTraceback("all")
	return debug.SetCrashOutput(f, debug.CrashOptions{})
}

// Logs son günlük satırlarını döndürür.
func Logs() string {
	mu.Lock()
	defer mu.Unlock()
	return strings.Join(logs, "\n")
}

// SetAuthKey: Start'tan önce çağrılır; boş değilse düğüm tarayıcı girişi olmadan bu anahtarla katılır.
func SetAuthKey(k string) {
	k = strings.TrimSpace(k)
	if k == "" {
		os.Unsetenv("TS_AUTHKEY")
		return
	}
	os.Setenv("TS_AUTHKEY", k)
}

// Start tsnet düğümünü kalıcı klasörle başlatır (ilk girişten sonra otomatik bağlanır).
// NOT: mu, s.Start() çağrısı sırasında TUTULMAZ (tsnet günlük yazarken aynı kilidi ister -> kilitlenme).
func Start(stateDir, hostname string) error {
	mu.Lock()
	if srv != nil || starting {
		mu.Unlock()
		return nil
	}
	starting = true
	mu.Unlock()
	defer func() {
		mu.Lock()
		starting = false
		mu.Unlock()
	}()
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	// Android'de HOME/TMPDIR yazılabilir bir yere işaret etmez; tsnet'in günlük ilkesi (logpolicy) bu yüzden çökebilir.
	base := filepath.Dir(stateDir)
	cache := filepath.Join(base, "cache")
	_ = os.MkdirAll(cache, 0o700)
	os.Setenv("HOME", base)
	os.Setenv("TMPDIR", cache)
	os.Setenv("XDG_CACHE_HOME", cache)
	os.Setenv("TS_LOGS_DIR", cache)
	os.Setenv("TS_NO_LOGS_NO_SUPPORT", "true") // günlükler Tailscale'e yüklenmesin
	lf := func(f string, a ...any) { logsAdd(fmt.Sprintf(f, a...)) }
	s := &tsnet.Server{Dir: stateDir, Hostname: hostname, Logf: lf, UserLogf: lf}
	if err := s.Start(); err != nil {
		return err
	}
	mu.Lock()
	srv = s
	mu.Unlock()
	return nil
}

func logsAdd(s string) { // mu tutulu değilken çağrılır (tsnet kendi iş parçacığından)
	mu.Lock()
	defer mu.Unlock()
	logs = append(logs, time.Now().Format("15:04:05 ")+s)
	if len(logs) > 300 {
		logs = logs[len(logs)-300:]
	}
}

type peerInfo struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Online bool   `json:"online"`
	Conn   string `json:"conn"`
}
type statusInfo struct {
	State   string     `json:"state"`
	AuthURL string     `json:"authUrl"`
	IP      string     `json:"ip"`
	Host    bool       `json:"host"`
	Proxy   bool       `json:"proxy"`
	Peers   []peerInfo `json:"peers"`
	Err     string     `json:"err"`
}

// Status durumu JSON olarak döndürür.
func Status() string {
	mu.Lock()
	s := srv
	st := statusInfo{Host: hostLn != nil, Proxy: proxyLn != nil}
	mu.Unlock()
	if s == nil {
		st.State = "Stopped"
		b, _ := json.Marshal(st)
		return string(b)
	}
	lc, err := s.LocalClient()
	if err != nil {
		st.Err = err.Error()
		b, _ := json.Marshal(st)
		return string(b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	t, err := lc.Status(ctx)
	if err != nil {
		st.State = "Starting"
		st.Err = err.Error()
		b, _ := json.Marshal(st)
		return string(b)
	}
	st.State = t.BackendState
	st.AuthURL = t.AuthURL
	if len(t.TailscaleIPs) > 0 {
		st.IP = t.TailscaleIPs[0].String()
	}
	for _, p := range t.Peer {
		pi := peerInfo{Name: p.HostName, Online: p.Online}
		if len(p.TailscaleIPs) > 0 {
			pi.IP = p.TailscaleIPs[0].String()
		}
		switch {
		case p.CurAddr != "":
			pi.Conn = "direct"
		case p.Relay != "":
			pi.Conn = "relay " + p.Relay
		default:
			pi.Conn = "-"
		}
		st.Peers = append(st.Peers, pi)
	}
	b, _ := json.Marshal(st)
	return string(b)
}

func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		io.Copy(dst, src)
		if tc, ok := dst.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
	a.Close()
	b.Close()
}

func noDelay(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
}

// StartHost: tailnet :tailPort -> 127.0.0.1:localPort köprüsü (sunucu açan taraf).
func StartHost(localPort, tailPort int) error {
	mu.Lock()
	s := srv
	if s == nil {
		mu.Unlock()
		return errors.New("önce Start")
	}
	if hostLn != nil {
		mu.Unlock()
		return nil
	}
	mu.Unlock()
	ln, err := s.Listen("tcp", ":"+strconv.Itoa(tailPort))
	if err != nil {
		return err
	}
	mu.Lock()
	hostLn = ln
	mu.Unlock()
	logf("host köprüsü açık: tailnet :%d -> 127.0.0.1:%d", tailPort, localPort)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				l, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(localPort), 5*time.Second)
				if err != nil {
					logf("yerel sunucuya bağlanılamadı: %v", err)
					c.Close()
					return
				}
				noDelay(l)
				pipe(c, l)
			}()
		}
	}()
	return nil
}

func withPort(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return addr + ":25565"
	}
	return addr
}

// StartProxy: 127.0.0.1:localPort -> uzak tailnet adresi. Port doluysa sonrakini dener; gerçek portu döndürür.
func StartProxy(remote string, localPort int) (int, error) {
	mu.Lock()
	s := srv
	if s == nil {
		mu.Unlock()
		return 0, errors.New("önce Start")
	}
	if proxyLn != nil {
		mu.Unlock()
		return 0, errors.New("proxy zaten açık")
	}
	mu.Unlock()
	remote = withPort(strings.TrimSpace(remote))
	var ln net.Listener
	var err error
	port := localPort
	for i := 0; i < 20; i++ {
		ln, err = net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err == nil {
			break
		}
		port++
	}
	if err != nil {
		return 0, err
	}
	mu.Lock()
	proxyLn = ln
	mu.Unlock()
	logf("proxy açık: 127.0.0.1:%d -> %s", port, remote)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				r, err := s.Dial(ctx, "tcp", remote)
				if err != nil {
					logf("uzak adrese bağlanılamadı (%s): %v", remote, err)
					c.Close()
					return
				}
				noDelay(c)
				pipe(c, r)
			}()
		}
	}()
	return port, nil
}

func putVarInt(b []byte, v int) []byte {
	u := uint32(v)
	for {
		if u&^0x7F == 0 {
			return append(b, byte(u))
		}
		b = append(b, byte(u&0x7F|0x80))
		u >>= 7
	}
}

func readVarInt(r *bufio.Reader) (int, error) {
	n, shift := 0, uint(0)
	for i := 0; i < 5; i++ {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n |= int(c&0x7F) << shift
		if c&0x80 == 0 {
			return n, nil
		}
		shift += 7
	}
	return 0, errors.New("varint çok uzun")
}

// Ping: Minecraft Java "sunucu durumu" isteği. viaTail=true ise tailnet üzerinden (addr = uzak adres),
// false ise yerel adrese (addr = 127.0.0.1:port) bağlanır. Yanıt JSON'unu (MOTD, oyuncu sayısı) döndürür.
func Ping(addr string, viaTail bool) (string, error) {
	addr = withPort(strings.TrimSpace(addr))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var c net.Conn
	var err error
	if viaTail {
		mu.Lock()
		s := srv
		mu.Unlock()
		if s == nil {
			return "", errors.New("önce Start")
		}
		c, err = s.Dial(ctx, "tcp", addr)
	} else {
		var d net.Dialer
		c, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	host, portS, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portS)
	var hs []byte
	hs = append(hs, 0x00)
	hs = putVarInt(hs, 767)
	hs = putVarInt(hs, len(host))
	hs = append(hs, host...)
	var pb [2]byte
	binary.BigEndian.PutUint16(pb[:], uint16(port))
	hs = append(hs, pb[:]...)
	hs = putVarInt(hs, 1)
	pkt := putVarInt(nil, len(hs))
	pkt = append(pkt, hs...)
	pkt = append(pkt, 0x01, 0x00)
	if _, err = c.Write(pkt); err != nil {
		return "", err
	}
	r := bufio.NewReader(c)
	if _, err = readVarInt(r); err != nil {
		return "", err
	}
	if _, err = readVarInt(r); err != nil {
		return "", err
	}
	n, err := readVarInt(r)
	if err != nil || n <= 0 || n > 1<<20 {
		return "", errors.New("beklenmeyen yanıt")
	}
	buf := make([]byte, n)
	if _, err = io.ReadFull(r, buf); err != nil {
		return "", err
	}
	s := string(buf)
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return s, nil
}

// StopBridges köprüleri kapatır (tsnet açık kalır).
func StopBridges() {
	mu.Lock()
	h, p := hostLn, proxyLn
	hostLn, proxyLn = nil, nil
	mu.Unlock()
	if h != nil {
		h.Close()
	}
	if p != nil {
		p.Close()
	}
}

// Stop her şeyi kapatır.
func Stop() {
	StopBridges()
	mu.Lock()
	s := srv
	srv = nil
	mu.Unlock()
	if s != nil {
		s.Close()
	}
}
