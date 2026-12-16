# -*- coding: utf-8 -*-
"""Pocket MC PC ortak yardımcılar: SSL kök sertifikaları, kesilince devam eden indirme (sha doğrulamalı), pencere simgesi, masaüstü kısayolu."""
import hashlib, os, socket, ssl, subprocess, sys, time, urllib.error, urllib.request, http.client

UA = {"User-Agent": "PocketMC-PC"}


def base_dir():
    return getattr(sys, "_MEIPASS", os.path.dirname(os.path.abspath(__file__)))


def ssl_fix():
    """PyInstaller exe'sinde sistem sertifikaları eksik olabilir (CERTIFICATE_VERIFY_FAILED). certifi paketini ekle."""
    ca = None
    try:
        import certifi
        ca = certifi.where()
    except Exception:
        for n in ("cacert.pem", os.path.join("certifi", "cacert.pem")):
            p = os.path.join(base_dir(), n)
            if os.path.isfile(p):
                ca = p; break
    if not ca or not os.path.isfile(ca):
        return
    os.environ.setdefault("SSL_CERT_FILE", ca)
    os.environ.setdefault("REQUESTS_CA_BUNDLE", ca)

    def ctx(*a, **k):
        c = ssl.create_default_context()      # Windows sertifika deposu
        try: c.load_verify_locations(ca)      # + certifi paketi
        except Exception: pass
        return c
    ssl._create_default_https_context = ctx


ssl_fix()

_NET_ERR = (urllib.error.URLError, socket.timeout, TimeoutError, ConnectionError, http.client.HTTPException, ssl.SSLError, OSError)


def fetch(url, dest, cb=None, sha256=None, sha1=None, tries=10, note=None, headers=None):
    """Kaldığı yerden devam eden indirme: bağlantı kopunca/yavaşlayınca yeniden dener, .part dosyasını sürdürür,
    bitince sha256/sha1 doğrular (uyuşmazsa baştan indirir)."""
    os.makedirs(os.path.dirname(os.path.abspath(dest)), exist_ok=True)
    tmp = dest + ".part"
    hd = dict(UA); hd.update(headers or {})
    bad_hash = 0
    err = None
    for attempt in range(1, tries + 1):
        try:
            have = os.path.getsize(tmp) if os.path.isfile(tmp) else 0
            req_h = dict(hd)
            if have: req_h["Range"] = "bytes=%d-" % have
            try:
                r = urllib.request.urlopen(urllib.request.Request(url, headers=req_h), timeout=25)
            except urllib.error.HTTPError as e:
                if e.code == 416 and have:        # dosya zaten tam inmiş olabilir
                    r = None
                else:
                    raise
            if r is not None:
                with r:
                    if have and r.status == 206:
                        mode, got = "ab", have
                        total = have + int(r.headers.get("Content-Length") or 0)
                    else:                            # sunucu devam etmeyi desteklemiyor: baştan
                        mode, got = "wb", 0
                        total = int(r.headers.get("Content-Length") or 0)
                    with open(tmp, mode) as f:
                        last = 0
                        while True:
                            b = r.read(64 * 1024)
                            if not b: break
                            f.write(b); got += len(b)
                            if cb and total and time.time() - last > 0.3:
                                cb(min(got / total, 1.0)); last = time.time()
                    if total and got < total:
                        raise ConnectionError("indirme yarıda kesildi (%d/%d)" % (got, total))
            # doğrulama
            if sha256 or sha1:
                h = hashlib.sha256() if sha256 else hashlib.sha1()
                with open(tmp, "rb") as f:
                    for b in iter(lambda: f.read(1 << 20), b""): h.update(b)
                if h.hexdigest().lower() != (sha256 or sha1).lower():
                    os.remove(tmp); bad_hash += 1
                    if bad_hash >= 3:
                        raise RuntimeError("İndirilen dosya doğrulanamadı (%s). Birkaç denemeden sonra da tutmadı." % ("sha256" if sha256 else "sha1"))
                    if note: note("Dosya doğrulanamadı, baştan indiriliyor (%d/3)…" % bad_hash)
                    continue
            os.replace(tmp, dest)
            if cb: cb(1.0)
            return
        except RuntimeError:
            raise
        except _NET_ERR as e:
            err = e
            if attempt >= tries: break
            wait = min(2 ** attempt, 20)
            if note: note("Bağlantı koptu, %d sn sonra kaldığı yerden devam (%d/%d)…" % (wait, attempt, tries))
            time.sleep(wait)
    hint = ""
    if "CERTIFICATE" in str(err).upper():
        hint = "\nOkul/iş ağı güvenli bağlantıyı denetliyor olabilir (kendi sertifikasıyla). Telefon hotspotu ile deneyin."
    elif isinstance(err, (socket.timeout, TimeoutError)) or "timed out" in str(err):
        hint = "\nAğ takılıyor ya da bu adres engelli olabilir: 'Ağ tanılama' ile bakın, olmazsa telefon hotspotu deneyin."
    raise RuntimeError("İndirilemedi (yarım dosya saklandı, tekrar denerseniz kaldığı yerden devam eder): %s%s" % (err, hint))


def set_icon(root):
    """Pencere + görev çubuğu simgesi (varsayılan tüy yerine)."""
    try: root.iconbitmap(os.path.join(base_dir(), "icon.ico"))
    except Exception: pass
    try:
        import tkinter as tk
        p = os.path.join(base_dir(), "icon.png")
        if os.path.isfile(p):
            root._pm_icon = tk.PhotoImage(file=p)
            root.iconphoto(True, root._pm_icon)
    except Exception: pass


def exe_path():
    return sys.executable if getattr(sys, "frozen", False) else None


def make_shortcut(name):
    """Masaüstüne kısayol (.lnk). Döndürür: (başarılı, mesaj)."""
    exe = exe_path()
    if os.name != "nt" or not exe:
        return False, "Kısayol yalnızca Windows'ta exe ile oluşturulur."
    ps = ("$d=[Environment]::GetFolderPath('Desktop');$s=(New-Object -ComObject WScript.Shell).CreateShortcut($d+'\\%s.lnk');"
          "$s.TargetPath='%s';$s.WorkingDirectory='%s';$s.IconLocation='%s,0';$s.Save();$d") % (name, exe, os.path.dirname(exe), exe)
    try:
        r = subprocess.run(["powershell", "-NoProfile", "-NonInteractive", "-Command", ps], capture_output=True, text=True, timeout=30, creationflags=0x08000000)
        if r.returncode == 0: return True, "Masaüstüne kısayol eklendi: " + name
        return False, (r.stderr or r.stdout or "bilinmeyen hata").strip()[:200]
    except Exception as e:
        return False, str(e)


# ---------- bu bilgisayara kurulum (yönetici izni gerekmez) ----------
def install_dir(name):
    return os.path.join(os.environ.get("LOCALAPPDATA") or os.path.expanduser("~"), "Programs", name)


def is_installed(name):
    e = exe_path()
    return bool(e) and os.path.normcase(os.path.dirname(e)) == os.path.normcase(install_dir(name))


def find_side(fallback_dir=None):
    """pocketmc-tail.exe (Tailscale yan programı): exe'nin içine gömülü kopya, yanındaki ya da bir üstteki."""
    cands = [os.path.join(base_dir(), "pocketmc-tail.exe")]
    e = exe_path()
    d = os.path.dirname(e) if e else (fallback_dir or os.path.dirname(os.path.abspath(__file__)))
    cands += [os.path.join(d, "pocketmc-tail.exe"), os.path.join(d, "..", "pocketmc-tail.exe")]
    for c in cands:
        if os.path.isfile(c): return c
    return cands[0]


def _lnk(path, target, workdir):
    ps = ("$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s');$s.TargetPath='%s';$s.WorkingDirectory='%s';"
          "$s.IconLocation='%s,0';$s.Save()") % (path.replace("'", "''"), target.replace("'", "''"), workdir.replace("'", "''"), target.replace("'", "''"))
    r = subprocess.run(["powershell", "-NoProfile", "-NonInteractive", "-Command", ps], capture_output=True, text=True, timeout=30, creationflags=0x08000000)
    if r.returncode != 0: raise RuntimeError((r.stderr or r.stdout or "kısayol oluşturulamadı").strip()[:200])


def _folder(kind):
    r = subprocess.run(["powershell", "-NoProfile", "-NonInteractive", "-Command", "[Environment]::GetFolderPath('%s')" % kind], capture_output=True, text=True, timeout=30, creationflags=0x08000000)
    return r.stdout.strip()


def install_self(name, exe_name, data_dir=None):
    """exe'yi Kullanıcı\\AppData\\Local\\Programs\\<name> altına kopyalar, masaüstü + Başlat menüsü kısayolu ve
    'Uygulamalar' listesinde kaldırma girişi ekler. Döndürür: (ok, mesaj, yeni_exe)."""
    src = exe_path()
    if os.name != "nt" or not src: return False, "Kurulum yalnızca Windows'ta exe ile yapılır.", None
    try:
        d = install_dir(name); os.makedirs(d, exist_ok=True)
        dst = os.path.join(d, exe_name)
        if os.path.normcase(src) != os.path.normcase(dst):
            import shutil; shutil.copy2(src, dst)
        desk = _folder("Desktop"); menu = os.path.join(_folder("Programs"), name + ".lnk")
        _lnk(os.path.join(desk, name + ".lnk"), dst, d); _lnk(menu, dst, d)
        un = os.path.join(d, "Kaldir.cmd")
        lines = ["@echo off", "chcp 65001 >nul", "taskkill /f /im pocketmc-tail.exe >nul 2>&1", 'taskkill /f /im "%s" >nul 2>&1' % exe_name,
                 'del "%s" "%s" 2>nul' % (os.path.join(desk, name + ".lnk"), menu),
                 'reg delete "HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\%s" /f >nul 2>&1' % name.replace(" ", "")]
        if data_dir:
            lines += ["echo.", "echo Dunyalar, ayarlar ve indirilen dosyalar da silinsin mi?", "echo %s" % data_dir,
                      'choice /c EH /n /m "E = evet, hepsini sil (geri alinamaz)   H = hayir, veriler kalsin: "',
                      'if errorlevel 2 (echo Veriler korundu.) else (rmdir /s /q "%s" & echo Veriler silindi.)' % data_dir]
        lines += ["echo %s kaldirildi." % name, 'start "" /min cmd /c "ping -n 3 127.0.0.1 >nul & rmdir /s /q "%s""' % d]
        with open(un, "w", encoding="utf-8") as f:
            f.write("\r\n".join(lines) + "\r\n")
        try:
            import winreg
            k = winreg.CreateKey(winreg.HKEY_CURRENT_USER, r"Software\Microsoft\Windows\CurrentVersion\Uninstall\\" + name.replace(" ", ""))
            for v, val in (("DisplayName", name), ("UninstallString", '"%s"' % un), ("DisplayIcon", dst), ("InstallLocation", d), ("Publisher", "Pocket MC")):
                winreg.SetValueEx(k, v, 0, winreg.REG_SZ, val)
            winreg.CloseKey(k)
        except Exception: pass
        return True, "%s kuruldu: masaüstü ve Başlat menüsü kısayolu eklendi." % name, dst
    except Exception as e:
        return False, "Kurulum yapılamadı: %s" % e, None


def relaunch(path):
    env = dict(os.environ, PYINSTALLER_RESET_ENVIRONMENT="1")
    for k in list(env):
        if k.startswith("_PYI") or k == "_MEIPASS2": env.pop(k, None)
    subprocess.Popen([path], cwd=os.path.dirname(path), env=env, creationflags=0x00000008 | 0x00000200, close_fds=True)


def offer_install(root, name, exe_name, cfg_get, cfg_set, data_dir=None):
    """İlk açılışta (kurulu değilse) izin ister. True dönerse uygulama kurulu kopyayla yeniden başlatıldı: çık."""
    from tkinter import messagebox
    if os.name != "nt" or not getattr(sys, "frozen", False) or is_installed(name) or cfg_get("inst_ask"): return False
    a = messagebox.askyesnocancel(name, "%s bu bilgisayara kurulsun mu?\n\n"
        "• Program, kullanıcı klasörüne kopyalanır (yönetici izni gerekmez)\n• Masaüstü ve Başlat menüsü kısayolu eklenir\n"
        "• Ayarlar > Uygulamalar listesinden kaldırılabilir\n• Dünyalarınız ve ayarlarınız etkilenmez\n\n"
        "Evet: kur   •   Hayır: kurma, bir daha sorma   •   İptal: şimdilik geç" % name)
    if a is None: return False
    cfg_set("inst_ask", True)
    if not a: return False
    ok, msg, dst = install_self(name, exe_name, data_dir)
    messagebox.showinfo(name, msg)
    if ok and dst:
        try: relaunch(dst); return True
        except Exception as e: messagebox.showwarning(name, "Kurulu kopya başlatılamadı, kısayoldan açın: %s" % e)
    return False


# ---------- ağ tanılama (okul / iş ağı) ----------
HOSTS = [("GitHub (motor/uygulama)", "https://github.com"), ("GitHub dosyaları", "https://objects.githubusercontent.com"),
         ("Java (Adoptium)", "https://api.adoptium.net"), ("Minecraft (Mojang)", "https://piston-meta.mojang.com"),
         ("Fabric", "https://meta.fabricmc.net"), ("Modrinth (modlar)", "https://api.modrinth.com"),
         ("Tailscale", "https://controlplane.tailscale.com")]


def diagnose(timeout=8):
    """Gerekli sitelere erişimi paralel dener. Döndürür: [(ad, ok, ayrıntı)]"""
    import threading
    res = [None] * len(HOSTS)

    def one(i, name, url):
        t0 = time.time()
        try:
            urllib.request.urlopen(urllib.request.Request(url, headers=UA, method="HEAD"), timeout=timeout).close()
            res[i] = (name, True, "%d ms" % int((time.time() - t0) * 1000))
        except urllib.error.HTTPError as e:
            res[i] = (name, True, "ulaşıldı (HTTP %d)" % e.code)      # sunucu cevap verdi = engel yok
        except Exception as e:
            m = str(getattr(e, "reason", e))
            if "CERTIFICATE" in m.upper(): m = "sertifika hatası (ağ trafiği denetleniyor olabilir)"
            elif "timed out" in m: m = "zaman aşımı (engelli olabilir)"
            res[i] = (name, False, m[:90])
    th = [threading.Thread(target=one, args=(i, n, u), daemon=True) for i, (n, u) in enumerate(HOSTS)]
    [t.start() for t in th]; [t.join(timeout + 3) for t in th]
    return [r or (HOSTS[i][0], False, "yanıt yok") for i, r in enumerate(res)]


def diagnose_text():
    rows = diagnose()
    t = "\n".join(("✓ " if ok else "✗ ") + n + " - " + d for n, ok, d in rows)
    bad = [n for n, ok, d in rows if not ok]
    if bad:
        t += "\n\nEngellenen adresler var. Okul/iş ağı bunları kapatmış olabilir: telefon hotspotu ile deneyin ya da ağ yöneticisinden bu adreslere izin isteyin."
    else:
        t += "\n\nTüm adreslere erişiliyor. Yavaşsa indirme kaldığı yerden devam eder."
    return t


# ---------- otomatik güncelleme (yalnızca Windows exe) ----------
import json, re, threading


def parse_ver(s):
    """'1.4.2' -> (1,4,2,1) ; '1.4.1-pre' -> (1,4,1,0) (ön sürüm aynı numaralı kararlıdan küçük)."""
    s = (s or "").strip().lstrip("vV")
    nums = tuple(int(x) for x in re.findall(r"\d+", s.split("-")[0]))
    return nums + ((0,) if "-" in s else (1,))


def latest_release(repo, prefix, allow_pre=False, api="https://api.github.com", timeout=10):
    """GitHub'daki en yeni (taslak olmayan) sürümü bulur. Setup exe + SHA256SUMS yoksa o sürüm sayılmaz."""
    req = urllib.request.Request("%s/repos/%s/releases?per_page=30" % (api, repo), headers=dict(UA, Accept="application/vnd.github+json"))
    with urllib.request.urlopen(req, timeout=timeout) as r:
        data = json.loads(r.read().decode("utf-8"))
    best = None
    for rel in data:
        tag = rel.get("tag_name", "")
        if rel.get("draft") or not tag.startswith(prefix): continue
        if rel.get("prerelease") and not allow_pre: continue
        assets = {a["name"]: a["browser_download_url"] for a in rel.get("assets", [])}
        setup = next((n for n in assets if n.endswith("-Setup.exe")), None)
        if not setup or "SHA256SUMS" not in assets: continue
        ver = tag[len(prefix):]
        item = {"version": ver, "key": parse_ver(ver), "name": setup, "url": assets[setup], "sums": assets["SHA256SUMS"], "notes": (rel.get("body") or "").strip()}
        if best is None or item["key"] > best["key"]: best = item
    return best


def _sha_for(sums_url, name, timeout=15):
    with urllib.request.urlopen(urllib.request.Request(sums_url, headers=UA), timeout=timeout) as r:
        for line in r.read().decode("utf-8", "replace").splitlines():
            p = line.strip().split()
            if len(p) >= 2 and p[-1].lstrip("*") == name: return p[0].lower()
    return None


def _update_dialog(root, name, cur, info, cfg_set):
    import tkinter as tk
    from tkinter import ttk
    d = tk.Toplevel(root); d.title(name + " güncellemesi"); d.resizable(False, False); d.transient(root)
    try: d.grab_set()
    except Exception: pass
    f = ttk.Frame(d, padding=18); f.pack()
    ttk.Label(f, text="Yeni sürüm var: %s" % info["version"], font=("Segoe UI", 12, "bold")).pack(anchor="w")
    ttk.Label(f, text="Şu an kullandığınız: %s" % cur).pack(anchor="w", pady=(2, 8))
    if info["notes"]:
        ttk.Label(f, text=info["notes"][:400], wraplength=380, justify="left").pack(anchor="w", pady=(0, 8))
    msg = ttk.Label(f, text="Güncelleyince uygulama kapanıp yeni sürümle yeniden açılır. Dünyalarınız ve ayarlarınız korunur.", wraplength=380, justify="left")
    msg.pack(anchor="w", pady=(0, 10))
    bar = ttk.Progressbar(f, length=380, maximum=100)
    row = ttk.Frame(f); row.pack(fill="x")
    btns = []

    def later(): d.destroy()

    def skip():
        cfg_set("skip_ver", info["version"]); d.destroy()

    def go():
        for b in btns: b.configure(state="disabled")
        bar.pack(fill="x", pady=(0, 8), before=row); msg.configure(text="İndiriliyor…")

        def work():
            try:
                tmp = os.path.join(os.environ.get("TEMP") or os.path.expanduser("~"), info["name"])
                sha = _sha_for(info["sums"], info["name"])
                if not sha: raise RuntimeError("Sürümde bu dosya için sha256 bulunamadı, güvenlik için kurulmadı.")
                fetch(info["url"], tmp, lambda p: root.after(0, lambda: bar.configure(value=p * 100)), sha256=sha,
                      note=lambda m: root.after(0, lambda: msg.configure(text=m)))
                root.after(0, lambda: msg.configure(text="Doğrulandı ✓ Kuruluyor, uygulama yeniden açılacak…"))
                subprocess.Popen([tmp, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/CLOSEAPPLICATIONS"], creationflags=0x00000008 | 0x00000200, close_fds=True)
                time.sleep(1.5); os._exit(0)
            except Exception as e:
                def fail():
                    msg.configure(text="Güncellenemedi: %s" % e)
                    for b in btns: b.configure(state="normal")
                root.after(0, fail)
        threading.Thread(target=work, daemon=True).start()
    for text, cmd in (("Güncelle", go), ("Daha sonra", later), ("Bu sürüm için bir daha sorma", skip)):
        b = ttk.Button(row, text=text, command=cmd); b.pack(side="left", padx=(0, 6)); btns.append(b)
    d.protocol("WM_DELETE_WINDOW", later)


def start_update_check(root, name, cur_version, repo, prefix, cfg_get, cfg_set, allow_pre=False, delay=4):
    """Açılışta arka planda bakar; yeni sürüm varsa (ve atlanmadıysa) sorar. Hata olursa sessizce geçer."""
    if os.name != "nt" or not getattr(sys, "frozen", False): return

    def work():
        time.sleep(delay)
        try:
            info = latest_release(repo, prefix, allow_pre)
            if not info or info["key"] <= parse_ver(cur_version): return
            if cfg_get("skip_ver") == info["version"]: return
            root.after(0, lambda: _update_dialog(root, name, cur_version, info, cfg_set))
        except Exception:
            pass
    threading.Thread(target=work, daemon=True).start()
