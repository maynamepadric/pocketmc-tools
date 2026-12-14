// pocketmc-tail: Pocket MC (Windows) için Tailscale yan programı. VPN/yönetici izni gerekmez (tsnet, kullanıcı alanı).
// Python uygulaması bu programı başlatır, 127.0.0.1 üzerindeki küçük bir HTTP arayüzüyle konuşur.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"pocketmc/tailside/tailbridge"
)

type reply struct {
	Ok  bool   `json:"ok"`
	V   any    `json:"v,omitempty"`
	Err string `json:"err,omitempty"`
}

func main() {
	dir := flag.String("dir", "", "tsnet durum klasörü")
	tok := flag.String("token", "", "erişim anahtarı")
	flag.Parse()
	if *dir == "" || *tok == "" {
		os.Exit(2)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	fmt.Printf("PORT=%d\n", ln.Addr().(*net.TCPAddr).Port)
	_ = os.Stdout.Sync()
	// Ana program kapanırsa (stdin kapanır) biz de kapanalım.
	go func() {
		r := bufio.NewReader(os.Stdin)
		for {
			if _, err := r.ReadByte(); err != nil {
				tailbridge.Stop()
				os.Exit(0)
			}
		}
	}()
	mux := http.NewServeMux()
	route := func(name string, f func(q url.Values) (any, error)) {
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			w.Header().Set("Content-Type", "application/json")
			if q.Get("t") != *tok {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(reply{Err: "yetkisiz"})
				return
			}
			v, err := f(q)
			if err != nil {
				_ = json.NewEncoder(w).Encode(reply{Err: err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(reply{Ok: true, V: v})
		})
	}
	atoi := func(s string, d int) int {
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
		return d
	}
	route("start", func(q url.Values) (any, error) {
		tailbridge.SetAuthKey(q.Get("key"))
		return nil, tailbridge.Start(*dir, q.Get("host"))
	})
	route("status", func(q url.Values) (any, error) {
		return json.RawMessage(tailbridge.Status()), nil
	})
	route("logs", func(q url.Values) (any, error) { return tailbridge.Logs(), nil })
	route("hostOn", func(q url.Values) (any, error) {
		p := atoi(q.Get("port"), 25565)
		return nil, tailbridge.StartHost(p, p)
	})
	route("hostOff", func(q url.Values) (any, error) { tailbridge.StopBridges(); return nil, nil })
	route("proxy", func(q url.Values) (any, error) {
		return tailbridge.StartProxy(q.Get("remote"), atoi(q.Get("port"), 25566))
	})
	route("ping", func(q url.Values) (any, error) {
		return tailbridge.Ping(q.Get("addr"), q.Get("via") == "1")
	})
	route("stop", func(q url.Values) (any, error) { tailbridge.Stop(); return nil, nil })
	route("quit", func(q url.Values) (any, error) {
		tailbridge.Stop()
		go os.Exit(0)
		return nil, nil
	})
	_ = http.Serve(ln, mux)
}
