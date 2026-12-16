# -*- coding: utf-8 -*-
"""Pocket MC Proxy (Windows) 1.0.0: hesap yok, VPN yok, yönetici izni yok. Adres + davet anahtarı -> 127.0.0.1:25566."""
import json, os, sys, threading, time, platform, datetime
import tkinter as tk
from tkinter import ttk
from tailpc import Side
import pcfix

VERSION = "1.1.1"
PORT = 25566
BG, PANEL, GOLD, TXT, MUTE = "#0B0716", "#140C26", "#F2C14E", "#F3ECFF", "#9A8FB8"
GREEN, AMBER, RED = "#56D68A", "#FFB020", "#FF5C6C"

def res(n):
    return os.path.join(getattr(sys, "_MEIPASS", os.path.dirname(os.path.abspath(__file__))), n)

HOME = os.path.join(os.environ.get("APPDATA") or os.path.expanduser("~"), "PocketMCProxy")
os.makedirs(HOME, exist_ok=True)
CFG = os.path.join(HOME, "config.json")

def load():
    try:
        with open(CFG, encoding="utf-8") as f: return json.load(f)
    except Exception: return {}

def save(d):
    try:
        with open(CFG, "w", encoding="utf-8") as f: json.dump(d, f)
    except Exception: pass

def exe_path():
    base = os.path.dirname(sys.executable if getattr(sys, "frozen", False) else os.path.abspath(__file__))
    for p in (os.path.join(base, "pocketmc-tail.exe"), os.path.join(base, "..", "pocketmc-tail.exe")):
        if os.path.isfile(p): return p
    return os.path.join(base, "pocketmc-tail.exe")

side = Side(pcfix.find_side(), HOME)
S = {"phase": "idle", "msg": "Bağlı değil", "gen": 0}
LOG = []

def say(s):
    LOG.append(time.strftime("%H:%M:%S") + "  " + s); del LOG[:-2000]

def connect(addr, key):
    S["gen"] += 1; g = S["gen"]
    S.update(phase="busy", msg="Bağlantı kuruluyor…")
    def w():
        try:
            try: side.call("stop", 10)
            except Exception: pass
            host = "pmp-" + "".join(ch for ch in platform.node().lower() if ch.isalnum() or ch == "-")[:18]
            side.call("start", 60, key=key, host=host); say("Tailscale düğümü başlatıldı (" + host + ")")
            ok, n, st, wiped = False, 0, "", False
            while g == S["gen"] and n < 60:
                time.sleep(1); n += 1
                try: st = (side.call("status", 10) or {}).get("state", "")
                except Exception: st = ""
                if st == "Running": ok = True; break
                if not wiped and n >= 3:       # "node nodekey ... already exists": eski cihaz kaydı çakışıyor -> temiz kayıtla bir kez yeniden dene
                    try: lg = side.call("logs", 10) or ""
                    except Exception: lg = ""
                    if "already exists" in str(lg):
                        wiped = True; say("Eski cihaz kaydı çakışıyor, temiz kayıtla yeniden deneniyor…")
                        try: side.call("stop", 10)
                        except Exception: pass
                        import shutil; shutil.rmtree(os.path.join(HOME, "tsnet_state"), ignore_errors=True)
                        side.call("start", 60, key=key, host=host); n = 0; continue
                if st == "NeedsLogin" and n >= 12: break
            if g != S["gen"]: return
            if not ok:
                why = "Anahtar geçersiz ya da süresi dolmuş. Sunucu sahibinden yenisini iste." if st == "NeedsLogin" else "Sunucuya ulaşılamadı. İnternetini ve anahtarı kontrol et."
                try: side.call("stop", 10)
                except Exception: pass
                S.update(phase="fail", msg=why); say("BAŞARISIZ: " + why); return
            p = int(side.call("proxy", 30, remote=addr, port=PORT)); say("Yerel proxy açık: 127.0.0.1:%d -> %s" % (p, addr))
            S.update(phase="ok", msg="Bağlandı", port=p)
            last = True
            while g == S["gen"]:
                time.sleep(3)
                try: up = (side.call("status", 10) or {}).get("state") == "Running"
                except Exception: up = False
                if up != last:
                    last = up; S.update(phase="ok" if up else "busy", msg="Bağlandı" if up else "Bağlantı yeniden kuruluyor…")
        except Exception as e:
            if g == S["gen"]: S.update(phase="fail", msg="Bağlanılamadı: " + str(e)); say("HATA: " + str(e))
    threading.Thread(target=w, daemon=True).start()

def disconnect():
    S["gen"] += 1; S.update(phase="idle", msg="Bağlı değil")
    def w():
        try: side.call("hostOff", 10); side.call("stop", 10)
        except Exception: pass
    threading.Thread(target=w, daemon=True).start(); say("Kesildi")

def main():
    cfg = load()
    r = tk.Tk(); r.title("Pocket MC Proxy"); r.configure(bg=BG); r.geometry("380x640"); r.minsize(360, 600)
    pcfix.set_icon(r)
    def _cg(k): return load().get(k)
    def _cs(k, v): d = load(); d[k] = v; save(d)
    try:
        if pcfix.offer_install(r, "Pocket MC Proxy", "PocketMCProxy.exe", _cg, _cs, HOME): r.destroy(); return
    except Exception: pass
    pcfix.start_update_check(r, "Pocket MC Proxy", VERSION, "maynamepadric/pocketmc-tools", "proxy-v", _cg, _cs)
    cv = tk.Canvas(r, width=150, height=150, bg=BG, highlightthickness=0); cv.pack(pady=(22, 6))
    ring = cv.create_oval(10, 10, 140, 140, outline=MUTE, width=8)
    dot = cv.create_text(75, 75, text="●", fill=MUTE, font=("Segoe UI", 34))
    title = tk.Label(r, text="Bağlı değil", bg=BG, fg=TXT, font=("Segoe UI", 17, "bold")); title.pack()
    sub = tk.Label(r, text="", bg=BG, fg=MUTE, font=("Segoe UI", 10), wraplength=330); sub.pack(pady=(2, 10))
    def entry(lbl, val, show=None):
        tk.Label(r, text=lbl, bg=BG, fg=MUTE, font=("Segoe UI", 9), anchor="w").pack(fill="x", padx=26)
        e = tk.Entry(r, bg=PANEL, fg=TXT, insertbackground=TXT, relief="flat", font=("Segoe UI", 11), show=show)
        e.insert(0, val); e.pack(fill="x", padx=26, pady=(2, 8), ipady=6); return e
    ea = entry("Sunucu adresi", cfg.get("addr", "")); ek = entry("Davet anahtarı", cfg.get("key", ""), "•")
    box = tk.Frame(r, bg=PANEL); box.pack(fill="x", padx=26, pady=4)
    tk.Label(box, text="Minecraft'ta bu adrese bağlan", bg=PANEL, fg=MUTE, font=("Segoe UI", 9)).pack(pady=(8, 0))
    addr = tk.Label(box, text="127.0.0.1:%d" % PORT, bg=PANEL, fg=GOLD, font=("Consolas", 16, "bold")); addr.pack()
    def copy():
        r.clipboard_clear(); r.clipboard_append("127.0.0.1:%d" % (S.get("port") or PORT)); cp.configure(text="Kopyalandı ✓")
        r.after(1500, lambda: cp.configure(text="Kopyala"))
    cp = tk.Button(box, text="Kopyala", command=copy, bg=GOLD, fg="#1A1000", relief="flat", font=("Segoe UI", 10, "bold"), cursor="hand2"); cp.pack(pady=(4, 10), ipadx=18)
    def go():
        a, k = ea.get().strip(), ek.get().strip()
        if not a or not k: S.update(phase="fail", msg="Adres ve anahtar boş olamaz."); return
        save({"addr": a, "key": k}); connect(a, k)
    def stop(): disconnect()
    row = tk.Frame(r, bg=BG); row.pack(fill="x", padx=26, pady=8)
    bc = tk.Button(row, text="Bağlan", command=go, bg=GOLD, fg="#1A1000", relief="flat", font=("Segoe UI", 12, "bold"), cursor="hand2"); bc.pack(side="left", expand=True, fill="x", ipady=7, padx=(0, 4))
    bk = tk.Button(row, text="Kes", command=stop, bg=PANEL, fg=TXT, relief="flat", font=("Segoe UI", 12), cursor="hand2"); bk.pack(side="left", expand=True, fill="x", ipady=7, padx=(4, 0))
    def export():
        d = os.path.join(os.path.expanduser("~"), "Downloads"); os.makedirs(d, exist_ok=True)
        p = os.path.join(d, "PocketMCProxy-gunluk-" + datetime.datetime.now().strftime("%Y%m%d-%H%M%S") + ".txt")
        try: side_logs = side.call("logs", 5) if side.alive() else ""
        except Exception: side_logs = ""
        with open(p, "w", encoding="utf-8") as f:
            f.write("Pocket MC Proxy %s günlüğü\nSistem: %s\nDurum: %s %s\n%s\n%s\n%s\n" % (VERSION, platform.platform(), S["phase"], S["msg"], "-" * 40, "\n".join(LOG), side_logs or ""))
        say("Günlük: " + p); sub.configure(text="Günlük kaydedildi: Downloads\\" + os.path.basename(p))
    tk.Button(r, text="Günlüğü dışa aktar (.txt)", command=export, bg=BG, fg=MUTE, relief="flat", font=("Segoe UI", 9), cursor="hand2").pack(pady=2)
    def net_diag():
        def w():
            t = pcfix.diagnose_text(); r.after(0, lambda: __import__("tkinter.messagebox", fromlist=["x"]).showinfo("Ağ tanılama", t))
        threading.Thread(target=w, daemon=True).start()
    tk.Button(r, text="Ağ tanılama (okul/iş ağı)", command=net_diag, bg=BG, fg=MUTE, relief="flat", font=("Segoe UI", 9), cursor="hand2").pack(pady=2)
    tk.Label(r, text="PROXY", bg=BG, fg=GOLD, font=("Segoe UI Black", 22, "bold")).pack(side="bottom", pady=(0, 10))
    tk.Label(r, text="v" + VERSION + " · hesap yok · VPN yok", bg=BG, fg=MUTE, font=("Segoe UI", 8)).pack(side="bottom")
    def tick():
        p = S["phase"]; col = {"idle": MUTE, "busy": AMBER, "ok": GREEN, "fail": RED}[p]
        cv.itemconfigure(ring, outline=col); cv.itemconfigure(dot, fill=col)
        title.configure(text={"idle": "Bağlı değil", "busy": "Bağlantı kuruluyor…", "ok": "Bağlandı ✓", "fail": "Bağlanılamadı ✗"}[p])
        if p != "idle" and not sub.cget("text").startswith("Günlük"): sub.configure(text=S["msg"])
        elif p == "idle" and not sub.cget("text").startswith("Günlük"): sub.configure(text="")
        addr.configure(text="127.0.0.1:%d" % (S.get("port") or PORT))
        bc.configure(state="disabled" if p in ("busy", "ok") else "normal")
        r.after(600, tick)
    def close():
        try: side.quit()
        finally: r.destroy()
    r.protocol("WM_DELETE_WINDOW", close); tick(); r.mainloop()

if __name__ == "__main__":
    main()
