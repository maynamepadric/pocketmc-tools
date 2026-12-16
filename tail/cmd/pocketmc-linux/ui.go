package main

const page = `<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>Pocket MC</title>
<style>
:root{--bg:#0B0716;--pn:#140C26;--pn2:#1B1333;--ln:#3B2C62;--ac:#B388FF;--tx:#F3ECFF;--mu:#9A8FB8;--gd:#F2C14E;--ok:#56D68A;--wn:#FFB020;--er:#FF5C6C}
*{box-sizing:border-box}body{margin:0;background:linear-gradient(#0B0716,#150D28);color:var(--tx);font:15px system-ui,sans-serif;min-height:100vh}
header{display:flex;align-items:center;gap:10px;padding:12px 16px;border-bottom:1px solid var(--ln);background:#150E2999;position:sticky;top:0}
header b{font-size:18px}header i{color:var(--mu);font-style:normal;font-size:12px;margin-left:auto}
nav{display:flex;gap:6px;padding:10px 12px;overflow:auto}nav button{background:var(--pn);color:var(--mu);border:1px solid var(--ln);border-radius:20px;padding:8px 16px;cursor:pointer;font-size:14px}
nav button.on{background:var(--ac);color:#1A0B33;border-color:var(--ac);font-weight:700}
main{max-width:760px;margin:0 auto;padding:6px 14px 40px}.p{display:none}.p.on{display:block}
.card{background:var(--pn2);border:1px solid var(--ln);border-radius:16px;padding:14px;margin:10px 0}
h3{margin:0 0 8px;font-size:15px;color:var(--ac)}label{display:block;color:var(--mu);font-size:12px;margin:8px 0 3px}
input,select{width:100%;background:var(--pn);color:var(--tx);border:1px solid var(--ln);border-radius:10px;padding:10px;font-size:15px}
button.b{background:var(--ac);color:#1A0B33;border:0;border-radius:12px;padding:11px 18px;font-weight:700;font-size:15px;cursor:pointer}
button.s{background:var(--pn);color:var(--tx);border:1px solid var(--ln);border-radius:12px;padding:11px 18px;font-size:15px;cursor:pointer}
button:disabled{opacity:.4;cursor:default}.row{display:flex;gap:8px;flex-wrap:wrap;align-items:center}
.dot{width:12px;height:12px;border-radius:50%;background:var(--mu);display:inline-block}
.bar{height:10px;background:var(--pn);border-radius:6px;overflow:hidden;margin-top:8px}.bar>div{height:100%;background:linear-gradient(90deg,var(--ac),var(--gd));width:0}
#con{background:#07040f;border:1px solid var(--ln);border-radius:12px;padding:10px;height:52vh;overflow:auto;font:12px/1.45 ui-monospace,monospace;white-space:pre-wrap;word-break:break-all}
.mu{color:var(--mu);font-size:13px}.gd{color:var(--gd);font:700 17px ui-monospace,monospace}
</style>
<header><span class=dot id=d></span><b>Pocket MC</b><span id=st class=mu>…</span><i id=ver></i></header>
<nav><button class=on data-t=srv>Sunucu</button><button data-t=con>Konsol</button><button data-t=net>Bağlantı</button><button data-t=abt>Hakkında</button></nav>
<main>
<div class="p on" id=srv>
 <div class=card><h3>Sunucu</h3><div class=row><button class=b id=go onclick="api('start')">Başlat</button><button class=s id=stp onclick="api('stop')">Durdur</button></div>
  <div class=mu id=sinfo style="margin-top:8px"></div>
  <div id=tk style="display:none"><div class=mu id=tkn></div><div class=bar><div id=tkb></div></div></div></div>
 <div class=card><h3>Kurulum / sürüm</h3><label>Minecraft sürümü</label><select id=mc></select>
  <label>Oyuncu adı (beyaz liste)</label><input id=pl placeholder="Steve">
  <label><input type=checkbox id=mods checked style="width:auto"> Hız modlarını kur (Fabric API, Lithium, FerriteCore, Krypton, ScalableLux)</label>
  <div class=row style="margin-top:10px"><button class=b id=ins onclick="inst()">Kur / güncelle</button></div>
  <div class=mu style="margin-top:6px">Java, Fabric, modlar ve oyun dosyaları kurulumda otomatik indirilir. Başlatırken eksik bir şey çıkarsa yine indirilir.</div></div>
 <div class=card><h3>Bellek</h3><label>RAM (MB)</label><input id=ram type=number min=512 step=256 onchange="cfg({ram:+this.value})"></div>
</div>
<div class=p id=con_p><div class=card><div id=con></div><div class=row style="margin-top:8px"><input id=ci placeholder="komut (ör. op Steve)" style="flex:1" onkeydown="if(event.key=='Enter')sendc()"><button class=b onclick="sendc()">Gönder</button></div>
 <div class=row style="margin-top:8px"><a class=mu href="/api/export">Günlüğü dışa aktar (.txt)</a></div></div></div>
<div class=p id=net>
 <div class=card><h3>Yerel ağ</h3><div class=mu>Aynı Wi-Fi'deki cihazlar için adres:</div><div class=gd id=lip>—</div></div>
 <div class=card><h3>Uzak sunucu (Tailscale)</h3><div class=mu>Hesap, VPN, root gerekmez. Sunucu açılınca otomatik bağlanır, kapanınca kapanır. Arkadaşların Pocket MC Proxy ile adres + anahtar girer.</div>
  <label>Tailscale davet anahtarı (tskey-auth-…)</label><input id=tk2 type=password placeholder="kayıtlı olduğu için boş bırakılabilir">
  <label><input type=checkbox id=tson style="width:auto"> Sunucu açılınca uzak erişimi aç</label>
  <div class=row style="margin-top:8px"><button class=b onclick="saveTs()">Kaydet</button></div>
  <div class=mu id=tsi style="margin-top:8px"></div><div class=gd id=tsa></div></div>
</div>
<div class=p id=abt><div class=card><h3>Pocket MC Linux</h3><div class=mu>Tek dosya, bağımlılıksız. Java'yı kendisi indirir. Veri: ~/.local/share/pocketmc<br><br>Pocket MC R (Rust motoru) Linux sürümü henüz yok; motor Linux için ayrıca derlenmeli.<br><br>Resmî bir Minecraft ürünü değildir.</div></div></div>
</main>
<script>
const $=id=>document.getElementById(id);let cur={};
document.querySelectorAll('nav button').forEach(b=>b.onclick=()=>{document.querySelectorAll('nav button').forEach(x=>x.classList.remove('on'));b.classList.add('on');document.querySelectorAll('.p').forEach(p=>p.classList.remove('on'));$(b.dataset.t=='con'?'con_p':b.dataset.t).classList.add('on')});
async function api(p,b){const r=await fetch('/api/'+p,{method:'POST',body:JSON.stringify(b||{})});const j=await r.json();if(j.err)alert(j.err);return j}
function cfg(o){api('cfg',o)}
function inst(){api('install',{MC:$('mc').value,Player:$('pl').value,Mods:$('mods').checked})}
function sendc(){const v=$('ci').value;$('ci').value='';api('cmd',{Cmd:v})}
function saveTs(){api('cfg',{ts_key:$('tk2').value,ts_on:$('tson').checked});$('tk2').value=''}
const C={'Çalışıyor':'#56D68A','Başlıyor…':'#FFB020','Kapanıyor…':'#FFB020','Kapalı':'#9A8FB8'};
async function tick(){try{const s=await(await fetch('/api/state')).json();cur=s;
$('st').textContent=s.status;$('d').style.background=C[s.status]||'#9A8FB8';$('ver').textContent='v'+s.version+' · '+s.arch;
const run=s.status!='Kapalı',busy=s.task.busy;$('go').disabled=run||busy||!s.mc;$('stp').disabled=!run;$('ins').disabled=run||busy;
$('sinfo').textContent=s.mc?('Kurulu: Minecraft '+s.mc):'Henüz kurulu değil: aşağıdan sürüm seçip Kur\'a bas.';
$('tk').style.display=(busy||s.task.err)?'block':'none';$('tkn').textContent=s.task.err?('Hata: '+s.task.err):s.task.name;$('tkb').style.width=Math.round(s.task.pct*100)+'%';
if(document.activeElement!==$('ram'))$('ram').value=s.ram;if(!$('pl').value&&s.player)$('pl').value=s.player;
$('lip').textContent=(s.ips||[]).map(i=>i+':'+s.port).join('   ')||'—';$('tson').checked=s.tsOn;
$('tsi').textContent=s.ts?('Tailscale: '+s.ts.state+(s.tsHost?' · köprü açık':'')+(s.ts.err?' · '+s.ts.err:'')):(s.hasKey?'Anahtar kayıtlı.':'Anahtar yok.');
$('tsa').textContent=(s.ts&&s.ts.ip)?(s.ts.ip+':'+s.port):''}catch(e){}setTimeout(tick,1500)}
tick();
fetch('/api/versions').then(r=>r.json()).then(v=>{$('mc').innerHTML=v.map(x=>'<option>'+x+'</option>').join('')});
const con=$('con');const es=new EventSource('/api/log');es.onmessage=e=>{const near=con.scrollTop+con.clientHeight>con.scrollHeight-40;con.textContent+=JSON.parse(e.data)+'\n';if(con.textContent.length>200000)con.textContent=con.textContent.slice(-150000);if(near)con.scrollTop=con.scrollHeight};
</script>`
