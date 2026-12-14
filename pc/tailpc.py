# -*- coding: utf-8 -*-
"""Pocket MC (Windows): Tailscale ("Uzak sunucu") bölümü.
pocketmc-tail.exe yan programı (Go/tsnet) ile 127.0.0.1 üzerinden konuşur. VPN ya da yönetici izni gerekmez.
Hem Pocket MC R PC hem Pocket MC J PC aynı dosyayı kullanır."""
import json, os, re, secrets, shutil, subprocess, sys, threading, time, urllib.parse, urllib.request, webbrowser

API = "https://api.tailscale.com/api/v2"
TAG = "tag:arkadas"
PROXY_PORT = 25566


class Side:
    """Yan programı başlatır ve küçük HTTP arayüzüyle konuşur."""
    def __init__(self, exe, state_dir):
        self.exe, self.dir = exe, state_dir
        self.p = None; self.port = 0; self.tok = secrets.token_hex(16); self.lock = threading.Lock()

    def alive(self): return self.p is not None and self.p.poll() is None

    def ensure(self):
        with self.lock:
            if self.alive() and self.port: return
            if not os.path.isfile(self.exe): raise RuntimeError("pocketmc-tail.exe bulunamadı: " + self.exe)
            os.makedirs(self.dir, exist_ok=True)
            flags = 0x08000000 if os.name == "nt" else 0   # CREATE_NO_WINDOW
            self.p = subprocess.Popen([self.exe, "-dir", os.path.join(self.dir, "tsnet_state"), "-token", self.tok],
                                      stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, creationflags=flags)
            line = self.p.stdout.readline().decode("utf-8", "replace").strip()
            m = re.match(r"PORT=(\d+)", line)
            if not m:
                self.kill(); raise RuntimeError("Tailscale yan programı başlamadı")
            self.port = int(m.group(1))

    def call(self, path, timeout=60, **params):
        self.ensure()
        q = urllib.parse.urlencode(dict({k: ("" if v is None else str(v)) for k, v in params.items()}, t=self.tok))
        with urllib.request.urlopen("http://127.0.0.1:%d/%s?%s" % (self.port, path, q), timeout=timeout) as r:
            j = json.loads(r.read().decode("utf-8", "replace"))
        if not j.get("ok"): raise RuntimeError(j.get("err") or "hata")
        return j.get("v")

    def kill(self):
        try:
            if self.p and self.p.poll() is None: self.p.kill()
        except Exception: pass
        self.p = None; self.port = 0

    def quit(self):
        try:
            if self.alive(): self.call("quit", 3)
        except Exception: pass
        self.kill()


# ---------- Tailscale yönetim API'si (davet anahtarı) ----------
def _http(method, url, body=None, ctype="application/json", auth=None, timeout=20):
    req = urllib.request.Request(url, data=(body.encode() if isinstance(body, str) else body), method=method)
    if body is not None: req.add_header("Content-Type", ctype)
    if auth: req.add_header("Authorization", "Bearer " + auth)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r: return r.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        raise RuntimeError("HTTP %d %s" % (e.code, e.read().decode("utf-8", "replace")[:300]))


def _oauth_token(cid, sec):
    b = urllib.parse.urlencode({"grant_type": "client_credentials", "client_id": cid, "client_secret": sec})
    return json.loads(_http("POST", API + "/oauth/token", b, "application/x-www-form-urlencoded"))["access_token"]


def _create_key(auth, tagged):
    create = {"reusable": True, "ephemeral": False, "preauthorized": True}
    if tagged: create["tags"] = [TAG]
    body = json.dumps({"capabilities": {"devices": {"create": create}}, "expirySeconds": 7776000, "description": "Pocket MC davet"})
    j = json.loads(_http("POST", API + "/tailnet/-/keys", body, auth=auth))
    return {"id": j["id"], "key": j["key"], "exp": j.get("expires", "")}


def create_key(safe, tok, cid, sec):
    return _create_key(_oauth_token(cid, sec), True) if safe else _create_key(tok, False)


def revoke_key(safe, tok, cid, sec, kid):
    auth = _oauth_token(cid, sec) if safe else tok
    _http("DELETE", API + "/tailnet/-/keys/" + kid, None, auth=auth)


# ---------- Arayüz ----------
def build(parent, H):
    """parent: Bağlantı sayfası (scroll_frame içi). H: yardımcılar sözlüğü."""
    import tkinter as tk
    from tkinter import ttk, messagebox
    card, L, eyebrow, clip, notify = H["card"], H["L"], H["eyebrow"], H["clip"], H["notify"]
    PANEL, FG, MUTED, AMBER, F = H["PANEL"], H["FG"], H["MUTED"], H["AMBER"], H["F"]
    GREEN, RED = "#4ade80", H["RED"]
    root = H["root"]
    side = Side(H["exe"], H["dir"])
    ST = {"started": False, "info": {}, "host": False, "msg": "", "busy": False, "proxy": 0, "prev": False}

    def tcfg():
        c = H["cfg"]().get("tail")
        return c if isinstance(c, dict) else {}
    def tset(**kw):
        c = H["cfg"](); t = c.get("tail") if isinstance(c.get("tail"), dict) else {}
        t.update(kw); c["tail"] = t; H["save_cfg"](c)
    def hostname():
        import platform
        return "pmc-" + re.sub(r"[^a-z0-9]", "-", platform.node().lower())[:20].strip("-")

    c = card(parent); c.pack(fill="x", padx=14, pady=(0, 14))
    eyebrow(c, "UZAK SUNUCU (Tailscale · sınırsız P2P)").pack(fill="x", padx=16, pady=(12, 2))
    stl = tk.Label(c, text="Bağlı değil ✗", bg=PANEL, fg=MUTED, font=(F, 11, "bold"), anchor="w"); stl.pack(fill="x", padx=16)
    L(c, "Sunucuyu başlatınca kendiliğinden bağlanır, kapatınca kapanır. Hesap açmadan arkadaşların davet anahtarıyla girer.", 9, color=MUTED, wraplength=700, justify="left").pack(fill="x", padx=16, pady=(0, 6))
    sw = tk.Frame(c, bg=PANEL); sw.pack(fill="x", padx=16, pady=(0, 6))
    bhost = ttk.Button(sw, text="Bağlantı kur"); bhost.pack(side="left")
    bguest = ttk.Button(sw, text="Bağlan"); bguest.pack(side="left", padx=6)
    hostf = tk.Frame(c, bg=PANEL); guestf = tk.Frame(c, bg=PANEL)
    cur = {"v": 0}
    def show(v):
        cur["v"] = v; tset(sub=v)
        hostf.pack_forget(); guestf.pack_forget()
        (hostf if v == 0 else guestf).pack(fill="x", padx=16, pady=(0, 12))
        bhost.configure(style="Acc.TButton" if v == 0 else "TButton"); bguest.configure(style="Acc.TButton" if v == 1 else "TButton")
    bhost.configure(command=lambda: show(0)); bguest.configure(command=lambda: show(1))

    def bg(fn):
        def w():
            try: fn()
            except Exception as e: ST["msg"] = str(e)[:200]
        threading.Thread(target=w, daemon=True).start()

    # ----- ortak bağlantı işlemleri -----
    def node_start(key=""):
        side.ensure(); side.call("start", 30, host=hostname(), key=key); ST["started"] = True

    def wait_running(sec=600):
        n = 0
        while n < sec and ST["started"]:
            if ST["info"].get("state") == "Running": return True
            time.sleep(1); n += 1
        return False

    def host_connect():
        try:
            if not ST["started"]: node_start()
            if wait_running() and not ST["info"].get("host"):
                side.call("hostOn", 15, port=H["port"]()); ST["host"] = True
        except Exception as e: ST["msg"] = str(e)[:200]

    def host_disconnect():
        try:
            if side.alive(): side.call("hostOff", 10)
            ST["host"] = False
        except Exception: pass

    def poll():
        while True:
            try:
                run = bool(H["running"]())
                if tcfg().get("auto", True):
                    if run and not ST["prev"]: bg(host_connect)
                    if not run and ST["prev"]: bg(host_disconnect)
                ST["prev"] = run
                if side.alive() and ST["started"]:
                    ST["info"] = side.call("status", 5) or {}
            except Exception: pass
            time.sleep(2)
    threading.Thread(target=poll, daemon=True).start()

    # ----- HOST sayfası -----
    addrv = tk.StringVar()
    tk.Label(hostf, textvariable=addrv, bg=PANEL, fg=FG, font=(F, 16, "bold"), anchor="w").pack(fill="x")
    hr1 = tk.Frame(hostf, bg=PANEL); hr1.pack(fill="x", pady=(2, 6))
    ttk.Button(hr1, text="Adresi kopyala", command=lambda: addrv.get() and clip(addrv.get())).pack(side="left")
    loginb = ttk.Button(hr1, text="Tarayıcıda giriş yap", style="Acc.TButton")
    loginb.configure(command=lambda: ST["info"].get("authUrl") and webbrowser.open(ST["info"]["authUrl"]))
    autov = tk.BooleanVar(value=tcfg().get("auto", True))
    ttk.Checkbutton(hr1, text="Sunucuyla birlikte otomatik aç", variable=autov, command=lambda: tset(auto=autov.get())).pack(side="left", padx=10)
    ttk.Button(hr1, text="Elle bağlan", command=lambda: bg(host_connect)).pack(side="left")

    kc = tk.Frame(hostf, bg=PANEL, highlightbackground=H["LINE"], highlightthickness=1); kc.pack(fill="x", pady=(4, 6))
    krow = tk.Frame(kc, bg=PANEL); krow.pack(fill="x", padx=10, pady=(8, 2))
    kdot = tk.Label(krow, text="●", bg=PANEL, fg=MUTED, font=(F, 12)); kdot.pack(side="left")
    tk.Label(krow, text=" Davet anahtarı", bg=PANEL, fg=FG, font=(F, 10, "bold")).pack(side="left")
    ktoggle = ttk.Button(krow, text="▼"); ktoggle.pack(side="right")
    kinfo = tk.Label(kc, text="", bg=PANEL, fg=FG, font=("Consolas", 10), anchor="w"); kinfo.pack(fill="x", padx=10)
    kbtns = tk.Frame(kc, bg=PANEL); kbtns.pack(fill="x", padx=10, pady=(2, 6))
    kform = tk.Frame(kc, bg=PANEL)
    kmsg = tk.Label(kc, text="", bg=PANEL, fg=AMBER, font=(F, 9), anchor="w", wraplength=680, justify="left"); kmsg.pack(fill="x", padx=10, pady=(0, 6))

    modev = tk.BooleanVar(value=bool(tcfg().get("safe", False)))
    tokv = tk.StringVar(value=tcfg().get("tok", "")); cidv = tk.StringVar(value=tcfg().get("cid", "")); secv = tk.StringVar(value=tcfg().get("sec", ""))
    mrow = tk.Frame(kform, bg=PANEL); mrow.pack(fill="x", pady=(4, 4))
    easyb = ttk.Button(mrow, text="Kolay (1 adım)"); easyb.pack(side="left")
    safeb = ttk.Button(mrow, text="Güvenli (etiketli, 3 adım)"); safeb.pack(side="left", padx=6)
    ef = tk.Frame(kform, bg=PANEL); sf = tk.Frame(kform, bg=PANEL)
    L(ef, "1) Sayfayı aç, hesabınla gir.  2) Generate access token (90 gün).  3) Çıkan tskey-api-… anahtarını buraya yapıştır.", 9, color=MUTED, wraplength=680, justify="left").pack(fill="x")
    ttk.Button(ef, text="Sayfayı aç", command=lambda: webbrowser.open("https://login.tailscale.com/admin/settings/keys")).pack(anchor="w", pady=4)
    ttk.Entry(ef, textvariable=tokv, show="•").pack(fill="x")
    L(sf, "1) Access controls > Definitions > Tags > Create tag: ad 'arkadas', owner 'autogroup:admin'.  2) Settings > Trust credentials > Add credential > OAuth: Auth Keys=Write, tag:arkadas.  3) Client ID ve Secret'ı yapıştır.", 9, color=MUTED, wraplength=680, justify="left").pack(fill="x")
    ttk.Button(sf, text="Tailscale'i aç", command=lambda: webbrowser.open("https://login.tailscale.com/admin/settings/trust-credentials")).pack(anchor="w", pady=4)
    ttk.Entry(sf, textvariable=cidv).pack(fill="x", pady=(0, 3)); ttk.Entry(sf, textvariable=secv, show="•").pack(fill="x")
    genb = ttk.Button(kform, text="Doğrula ve anahtar oluştur", style="Acc.TButton"); genb.pack(anchor="w", pady=(6, 4))
    def set_mode(safe):
        modev.set(safe); tset(safe=safe)
        ef.pack_forget(); sf.pack_forget(); (sf if safe else ef).pack(fill="x", pady=(0, 2))
        easyb.configure(style="TButton" if safe else "Acc.TButton"); safeb.configure(style="Acc.TButton" if safe else "TButton")
    easyb.configure(command=lambda: set_mode(False)); safeb.configure(command=lambda: set_mode(True))
    kopen = {"v": not tcfg().get("key")}
    def kshow():
        kform.pack_forget()
        if kopen["v"]: kform.pack(fill="x", padx=10, pady=(0, 6))
        ktoggle.configure(text="▲" if kopen["v"] else "▼")
    def ktog(): kopen["v"] = not kopen["v"]; kshow()
    ktoggle.configure(command=ktog)
    set_mode(modev.get()); kshow()

    def do_gen(renew):
        def w():
            ST["busy"] = True; ST["msg"] = "Anahtar hazırlanıyor…"
            try:
                t = tcfg(); safe = bool(t.get("safe"))
                tset(tok=tokv.get().strip(), cid=cidv.get().strip(), sec=secv.get().strip())
                t = tcfg()
                if renew and t.get("kid"):
                    try: revoke_key(safe, t.get("tok", ""), t.get("cid", ""), t.get("sec", ""), t["kid"])
                    except Exception: pass
                k = create_key(safe, t.get("tok", ""), t.get("cid", ""), t.get("sec", ""))
                tset(kid=k["id"], key=k["key"], exp=k["exp"], ok=True); ST["msg"] = ""; kopen["v"] = False
            except Exception as e:
                tset(ok=False); ST["msg"] = "Anahtar hatası: " + str(e)[:200]
            ST["busy"] = False
        threading.Thread(target=w, daemon=True).start()
    genb.configure(command=lambda: do_gen(False))
    ttk.Button(kbtns, text="Kopyala", style="Acc.TButton", command=lambda: tcfg().get("key") and clip(tcfg()["key"])).pack(side="left")
    ttk.Button(kbtns, text="Yenile", command=lambda: do_gen(True)).pack(side="left", padx=6)
    def revoke_now():
        def w():
            t = tcfg()
            try:
                if t.get("kid"): revoke_key(bool(t.get("safe")), t.get("tok", ""), t.get("cid", ""), t.get("sec", ""), t["kid"])
            except Exception as e: ST["msg"] = "İptal hatası: " + str(e)[:150]
            tset(kid="", key="", exp="", ok=False); kopen["v"] = True
        threading.Thread(target=w, daemon=True).start()
    ttk.Button(kbtns, text="İptal et", style="Del.TButton", command=revoke_now).pack(side="left")

    def wipe():
        if not messagebox.askyesno("Hesap bağlantısı", "Bu bilgisayarın Tailscale girişi ve kayıtlı anahtarlar silinsin mi? Tekrar bağlanmak için yeniden giriş gerekir."): return
        def w():
            ST["started"] = False; ST["host"] = False; ST["info"] = {}
            side.quit(); time.sleep(1)
            shutil.rmtree(os.path.join(H["dir"], "tsnet_state"), ignore_errors=True)
            shutil.rmtree(os.path.join(H["dir"], "cache"), ignore_errors=True)
            c0 = H["cfg"](); c0.pop("tail", None); H["save_cfg"](c0); ST["msg"] = "Silindi"
        threading.Thread(target=w, daemon=True).start()
    ttk.Button(hostf, text="Hesabı sil (bu bilgisayardan çıkış)", style="Del.TButton", command=wipe).pack(anchor="w", pady=(0, 2))

    # ----- MİSAFİR sayfası -----
    gname = tk.StringVar(); gaddr = tk.StringVar(value=tcfg().get("remote", "")); gkey = tk.StringVar(value=tcfg().get("gkey", ""))
    L(guestf, "Arkadaşının sunucusuna bağlan. Hesap ya da giriş gerekmez, adres ve davet anahtarı yeter.", 9, color=MUTED, wraplength=680, justify="left").pack(fill="x", pady=(0, 4))
    lb = tk.Listbox(guestf, height=3, bg=H["DARK"], fg=FG, selectbackground=H["ACC"], selectforeground=H["ON"], relief="flat", highlightthickness=1, highlightbackground=H["LINE"], font=(F, 10), exportselection=False)
    lb.pack(fill="x", pady=(0, 4))
    def srvs(): return tcfg().get("servers", []) or []
    def fill_list():
        lb.delete(0, "end")
        for s in srvs(): lb.insert("end", s.get("name") or s.get("addr"))
    def pick(_=None):
        i = lb.curselection()
        if i:
            s = srvs()[i[0]]; gname.set(s.get("name", "")); gaddr.set(s.get("addr", "")); gkey.set(s.get("key", ""))
    lb.bind("<<ListboxSelect>>", pick); fill_list()
    for lab, var, sh in (("Ad", gname, ""), ("Sunucu adresi (100.x.y.z:25565)", gaddr, ""), ("Davet anahtarı (tskey-auth-…)", gkey, "•")):
        L(guestf, lab, 9, color=MUTED).pack(fill="x")
        ttk.Entry(guestf, textvariable=var, show=sh).pack(fill="x", pady=(0, 3))
    gr = tk.Frame(guestf, bg=PANEL); gr.pack(fill="x", pady=(4, 2))
    gres = tk.Label(guestf, text="", bg=PANEL, fg=FG, font=("Consolas", 10), anchor="w", wraplength=680, justify="left"); gres.pack(fill="x")
    def say(s): ST["gres"] = s
    def guest_connect():
        def w():
            try:
                addr = gaddr.get().strip(); key = gkey.get().strip()
                tset(remote=addr, gkey=key); say("Bağlanıyor…")
                if ST["started"] and ST["info"].get("state") != "Running":
                    side.call("stop", 10); ST["started"] = False; ST["info"] = {}
                if not ST["started"]: node_start(key)
                if not wait_running(60): say("Bağlanılamadı: anahtar süresi dolmuş ya da yanlış olabilir."); return
                p = side.call("proxy", 15, remote=addr, port=PROXY_PORT); ST["proxy"] = int(p)
                say("Bağlandı ✓  Minecraft'ta sunucu adresi: 127.0.0.1:%d" % int(p))
            except Exception as e: say("Hata: " + str(e)[:200])
        threading.Thread(target=w, daemon=True).start()
    def guest_ping():
        def w():
            try: say("Sunucu: " + str(side.call("ping", 25, addr=gaddr.get().strip(), via="1")))
            except Exception as e: say("Hata: " + str(e)[:200])
        threading.Thread(target=w, daemon=True).start()
    def guest_stop():
        def w():
            try: side.call("stop", 10)
            except Exception: pass
            ST["started"] = False; ST["host"] = False; ST["info"] = {}; ST["proxy"] = 0; say("")
        threading.Thread(target=w, daemon=True).start()
    def guest_save():
        a = gaddr.get().strip()
        if not a: return
        n = gname.get().strip() or a
        l = [s for s in srvs() if s.get("addr") != a] + [{"name": n, "addr": a, "key": gkey.get().strip()}]
        tset(servers=l); fill_list()
    def guest_del():
        i = lb.curselection()
        if i:
            l = srvs(); del l[i[0]]; tset(servers=l); fill_list()
    ttk.Button(gr, text="Bağlan", style="Acc.TButton", command=guest_connect).pack(side="left")
    ttk.Button(gr, text="Sunucuyu dene", command=guest_ping).pack(side="left", padx=6)
    ttk.Button(gr, text="Kes", command=guest_stop).pack(side="left")
    ttk.Button(gr, text="Kaydet", command=guest_save).pack(side="left", padx=6)
    ttk.Button(gr, text="Sil", style="Del.TButton", command=guest_del).pack(side="left")

    # ----- günlük dışa aktar -----
    def export_log():
        def w():
            try:
                lines = str(side.call("logs", 8) or "") if side.alive() else "(yan program çalışmıyor)"
            except Exception as e: lines = "günlük alınamadı: " + str(e)
            try:
                import platform
                d = os.path.join(os.path.expanduser("~"), "Downloads"); os.makedirs(d, exist_ok=True)
                p = os.path.join(d, "PocketMC-baglanti-gunlugu-%s.txt" % time.strftime("%Y%m%d-%H%M%S"))
                i = ST["info"]
                with open(p, "w", encoding="utf-8") as f:
                    f.write("Pocket MC Tailscale günlüğü\nSistem: %s\nDurum: %s IP: %s host=%s\n%s\n%s\n" % (platform.platform(), i.get("state"), i.get("ip"), i.get("host"), "-" * 40, lines))
                ST["msg"] = "Kaydedildi: " + p
            except Exception as e: ST["msg"] = "Kaydedilemedi: " + str(e)
        threading.Thread(target=w, daemon=True).start()
    ttk.Button(c, text="Günlüğü dışa aktar (.txt)", command=export_log).pack(anchor="w", padx=16, pady=(0, 12))

    # ----- ekranı tazele -----
    def refresh():
        try:
            i = ST["info"] or {}; s = i.get("state", "")
            run = s == "Running"
            if run: stl.configure(text="Bağlı ✓   %s" % i.get("ip", ""), fg=GREEN)
            elif s == "NeedsLogin": stl.configure(text="Giriş bekleniyor…", fg=AMBER)
            elif ST["started"]: stl.configure(text="Bağlanıyor…", fg=AMBER)
            else: stl.configure(text="Bağlı değil ✗", fg=MUTED)
            addrv.set(("%s:%d" % (i.get("ip"), H["port"]())) if (i.get("host") and i.get("ip")) else "")
            if s == "NeedsLogin" and i.get("authUrl"):
                if not loginb.winfo_ismapped(): loginb.pack(side="left", padx=(0, 6))
            elif loginb.winfo_ismapped(): loginb.pack_forget()
            t = tcfg(); k = t.get("key", "")
            kdot.configure(fg=GREEN if (t.get("ok") and k) else MUTED)
            kinfo.configure(text=(k[:18] + "…   bitiş: " + str(t.get("exp", ""))) if k else "Henüz anahtar yok")
            if k: kbtns.pack(fill="x", padx=10, pady=(2, 6))
            else: kbtns.pack_forget()
            kmsg.configure(text=ST["msg"])
            gres.configure(text=ST.get("gres", ""))
        except Exception: pass
        root.after(1000, refresh)
    show(tcfg().get("sub", 0)); refresh()
    return {"quit": side.quit}
