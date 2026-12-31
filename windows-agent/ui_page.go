package main

func renderDesktopUIHTML(csrf string) string {
	return `<!DOCTYPE html>
<html lang="pl">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>PCRemote</title>
<style>
*{box-sizing:border-box}
:root{
  --bg:#090d1a;
  --panel:#11182c;
  --panel2:#17213b;
  --line:#243256;
  --text:#eef2ff;
  --muted:#8fa0c2;
  --accent:#3b82f6;
  --accent2:#2563eb;
  --ok:#22c55e;
  --warn:#f59e0b;
  --err:#ef4444;
}
html,body{margin:0;height:100%;background:var(--bg);color:var(--text);font-family:-apple-system,Segoe UI,Roboto,sans-serif;font-size:14px}
body{display:flex;flex-direction:column;overflow:hidden}
header{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:14px 20px;background:var(--panel);border-bottom:1px solid var(--line);-webkit-app-region:drag}
.brand{display:flex;align-items:center;gap:12px}
.logo{width:36px;height:36px;flex-shrink:0;border-radius:10px;background:linear-gradient(135deg,#2563eb,#1e3a8a);display:flex;align-items:center;justify-content:center;font-weight:800;font-size:14px;border:1px solid rgba(147,197,253,.35)}
.title{font-weight:700;font-size:16px;line-height:1.1}
.sub{font-size:12px;color:var(--muted)}
.pills{display:flex;align-items:center;gap:8px;flex-wrap:wrap;-webkit-app-region:no-drag}
.pill{padding:6px 11px;border-radius:999px;background:var(--panel2);border:1px solid var(--line);font-size:12px;font-weight:600;display:flex;align-items:center;gap:6px;white-space:nowrap}
.dot{width:8px;height:8px;min-width:8px;min-height:8px;max-width:8px;max-height:8px;flex-shrink:0;border-radius:50%;background:var(--muted)}
.dot.ok{background:var(--ok);box-shadow:0 0 8px rgba(34,197,94,.65)}
.dot.warn{background:var(--warn)}
.dot.err{background:var(--err)}
.layout{flex:1;display:grid;grid-template-columns:190px 1fr;min-height:0}
nav{background:#0c1224;border-right:1px solid var(--line);padding:14px 10px;display:flex;flex-direction:column;gap:6px}
nav button{background:transparent;border:0;color:var(--muted);text-align:left;padding:10px 12px;border-radius:10px;font-weight:600;font-size:13px;cursor:pointer;display:flex;align-items:center;gap:9px}
nav button:hover{background:var(--panel2);color:var(--text)}
nav button.active{background:rgba(59,130,246,.18);color:#93c5fd;border:1px solid rgba(59,130,246,.35)}
nav .spacer{flex:1}
nav button.quit{color:#fca5a5}
nav button.quit:hover{background:rgba(239,68,68,.16)}
main{padding:18px 20px;overflow:auto;display:grid;gap:14px;align-content:start}
.tab{display:none;gap:14px}
.tab.active{display:grid}
.card{background:var(--panel);border:1px solid var(--line);border-radius:16px;padding:18px}
.card h2{margin:0 0 12px;font-size:15px}
.pair-grid{display:grid;grid-template-columns:256px 1fr;gap:20px;align-items:start}
@media(max-width:780px){.layout{grid-template-columns:1fr}.pair-grid{grid-template-columns:1fr}}
.qr{width:256px;height:256px;background:#fff;border-radius:14px;padding:10px;display:flex;align-items:center;justify-content:center}
.qr svg{width:100%;height:100%}
label{display:block;font-size:12px;color:var(--muted);margin:10px 0 4px}
input,select{width:100%;padding:9px 11px;border-radius:10px;border:1px solid var(--line);background:#0a1020;color:var(--text);font-size:13px;font-family:Consolas,monospace}
input.plain{font-family:inherit}
.row{display:flex;gap:8px;align-items:center}
.row.wrap{flex-wrap:wrap}
button.btn{background:var(--accent);color:#fff;border:0;border-radius:10px;padding:9px 14px;font-weight:600;cursor:pointer;font-size:13px;white-space:nowrap}
button.btn:hover{background:var(--accent2)}
button.btn.sec{background:var(--panel2);border:1px solid var(--line)}
button.btn.sec:hover{background:#1f2c4e}
button.btn.err{background:#dc2626}
button.btn.err:hover{background:#b91c1c}
.metrics{display:grid;grid-template-columns:repeat(4,1fr);gap:10px}
@media(max-width:780px){.metrics{grid-template-columns:repeat(2,1fr)}}
.metric{background:var(--bg);border:1px solid var(--line);border-radius:12px;padding:12px}
.metric .k{font-size:11px;color:var(--muted)}
.metric .v{font-size:18px;font-weight:700;margin-top:4px}
.bar{height:5px;border-radius:999px;background:#1d2846;margin-top:8px;overflow:hidden}
.bar > i{display:block;height:100%;background:var(--accent)}
.toggle-row{display:flex;align-items:center;justify-content:space-between;padding:10px 0;border-bottom:1px solid rgba(36,50,86,.6)}
.toggle-row:last-child{border-bottom:0}
.muted{font-size:12px;color:var(--muted)}
.warn{margin-top:10px;padding:10px 12px;border-radius:10px;background:#351920;border:1px solid #7f1d1d;color:#fecaca;font-size:12px;word-break:break-word}
.logs{background:#070b15;border:1px solid var(--line);border-radius:12px;padding:12px;font-family:Consolas,monospace;font-size:12px;max-height:430px;overflow:auto;display:grid;gap:4px}
.log-line{display:flex;gap:8px;line-height:1.4}
.log-line .t{color:#64748b;flex-shrink:0}
.log-line.ok .m{color:#86efac}
.log-line.warn .m{color:#fcd34d}
.log-line.error .m{color:#fca5a5}
.toast{position:fixed;bottom:18px;right:18px;background:#17213b;border:1px solid #3b82f6;color:#fff;padding:10px 14px;border-radius:10px;font-size:13px;font-weight:600;opacity:0;pointer-events:none;transition:opacity .18s}
.toast.show{opacity:1}
</style>
</head>
<body>
<header>
  <div class="brand">
    <div class="logo">PC</div>
    <div>
      <div class="title" id="devName">PCRemote</div>
      <div class="sub" id="uptimeSub">Startowanie...</div>
    </div>
  </div>
  <div class="pills">
    <div class="pill"><span class="dot" id="dotTunnel"></span><span id="txtTunnel">Tunel</span></div>
    <div class="pill"><span class="dot ok"></span><span id="txtClients">0 telefonów</span></div>
  </div>
</header>
<div class="layout">
  <nav>
    <button class="active" data-tab="pair">Parowanie i QR</button>
    <button data-tab="control">Sterowanie</button>
    <button data-tab="settings">Ustawienia</button>
    <button data-tab="logs">Logi na żywo</button>
    <div class="spacer"></div>
    <button class="quit" onclick="quitApp()">Zakończ PCRemote</button>
  </nav>
  <main>
    <section class="tab active" id="tab-pair">
      <div class="metrics">
        <div class="metric"><div class="k">CPU</div><div class="v" id="mCpu">0%</div><div class="bar"><i id="bCpu" style="width:0%"></i></div></div>
        <div class="metric"><div class="k">RAM</div><div class="v" id="mRam">0%</div><div class="bar"><i id="bRam" style="width:0%"></i></div></div>
        <div class="metric"><div class="k">Dysk C: wolne</div><div class="v" id="mDisk">-</div><div class="bar"><i id="bDisk" style="width:0%"></i></div></div>
        <div class="metric"><div class="k">Połączenia</div><div class="v" id="mConn">0</div><div class="muted" id="mBat">Zasilanie sieciowe</div></div>
      </div>
      <div class="card pair-grid">
        <div class="qr" id="qrBox"></div>
        <div>
          <h2>Połącz iPhone'a</h2>
          <div class="muted">Zeskanuj kod QR w aplikacji PCRemote albo wklej kod parowania. Panel działa wyłącznie lokalnie na tym PC.</div>
          <div id="tunnelErr" class="warn" style="display:none"></div>
          <label>Adres internetowy (Cloudflare Tunnel)</label>
          <div class="row"><input id="netUrl" readonly value=""><button class="btn" onclick="copyField('netUrl')">Kopiuj</button></div>
          <label>Adres lokalny (Wi-Fi / LAN)</label>
          <div class="row"><input id="lanUrl" readonly value=""><button class="btn sec" onclick="copyField('lanUrl')">Kopiuj</button></div>
          <label>Token dostępu</label>
          <div class="row">
            <input id="tokVal" type="password" readonly value="">
            <button class="btn sec" onclick="toggleToken()">Pokaż</button>
            <button class="btn sec" onclick="copyField('tokVal')">Kopiuj</button>
          </div>
          <label>Kod parowania (PCR:...)</label>
          <div class="row"><input id="pairCode" readonly value=""><button class="btn" onclick="copyField('pairCode')">Kopiuj kod</button></div>
          <div class="row wrap" style="margin-top:14px">
            <button class="btn sec" onclick="restartTunnel()">Restartuj tunel</button>
            <button class="btn err" onclick="resetToken()">Resetuj token</button>
          </div>
        </div>
      </div>
    </section>

    <section class="tab" id="tab-control">
      <div class="card">
        <h2>Szybkie akcje</h2>
        <div class="row wrap">
          <button class="btn" onclick="restartTunnel()">Restartuj tunel Cloudflare</button>
          <button class="btn sec" onclick="stopTunnel()">Zatrzymaj tunel</button>
          <button class="btn sec" onclick="releaseInputs()">Zwolnij klawisze i mysz</button>
          <button class="btn err" onclick="disconnectAll()">Rozłącz wszystkie telefony</button>
        </div>
      </div>
      <div class="card">
        <h2>Stan połączeń</h2>
        <div class="toggle-row">
          <div><div><b>Tunel internetowy</b></div><div class="muted" id="ctrlTunnelInfo">-</div></div>
          <span class="pill" id="ctrlTunnelBadge">-</span>
        </div>
        <div class="toggle-row">
          <div><div><b>Sieć lokalna (Wi-Fi / LAN)</b></div><div class="muted" id="ctrlLanInfo">-</div></div>
          <span class="pill" id="ctrlLanBadge">-</span>
        </div>
        <div class="toggle-row">
          <div><div><b>Plik konfiguracji</b></div><div class="muted" id="cfgPath">-</div></div>
        </div>
      </div>
    </section>

    <section class="tab" id="tab-settings">
      <div class="card">
        <h2>Aplikacja PC</h2>
        <div class="toggle-row">
          <div><div><b>Uruchamiaj z Windowsem</b></div><div class="muted">Startuje po cichu w zasobniku systemowym przy logowaniu</div></div>
          <button class="btn sec" id="btnAutoStart" onclick="toggleAutoStart()">Wyłączone</button>
        </div>
        <label>Nazwa komputera (widoczna w aplikacji)</label>
        <input class="plain" id="setDeviceName" placeholder="Mój PC">
        <div class="row wrap" style="margin-top:12px">
          <button class="btn" onclick="saveGeneral()">Zapisz nazwę</button>
        </div>
        <label style="margin-top:16px">Płynność podglądu ekranu</label>
        <div class="row">
          <select id="setStreamMode">
            <option value="smooth">Płynny (30 fps, ~1190px)</option>
            <option value="ultra">Ultra płynny (45 fps, ~1000px)</option>
            <option value="sharp">Ostry (24 fps, ~1536px)</option>
            <option value="client">Według ustawień z iPhone'a</option>
          </select>
          <button class="btn" onclick="saveStreamMode()">Zastosuj</button>
        </div>
      </div>
      <div class="card">
        <h2>Tunel internetowy (Cloudflare)</h2>
        <div class="muted">Quick Tunnel działa bez konta, ale generuje nowy adres po restarcie. Jeśli masz stały Cloudflare Named Tunnel, wybierz go poniżej.</div>
        <label>Tryb tunelu</label>
        <select id="setTunnelMode">
          <option value="quick">Quick Tunnel (automatyczny)</option>
          <option value="named">Named Tunnel (stały adres)</option>
        </select>
        <label>Cloudflare Tunnel Token (tylko Named)</label>
        <input id="setTunnelToken" placeholder="eyJhIjoi...">
        <label>Stały adres publiczny (tylko Named)</label>
        <input id="setPublicUrl" placeholder="https://pc.twojadomena.pl">
        <div class="row wrap" style="margin-top:14px">
          <button class="btn" onclick="saveTunnel()">Zapisz i uruchom tunel</button>
        </div>
      </div>
    </section>

    <section class="tab" id="tab-logs">
      <div class="card">
        <div class="row" style="justify-content:space-between;margin-bottom:10px">
          <h2 style="margin:0">Dziennik zdarzeń</h2>
          <button class="btn sec" onclick="clearLogs()">Wyczyść</button>
        </div>
        <div class="logs" id="logsBox"></div>
      </div>
    </section>
  </main>
</div>
<div class="toast" id="toast"></div>
<script>
const CSRF = "` + csrf + `";
let lastQR = "";
let settingsLoaded = false;
let autoStartOn = false;

document.querySelectorAll("nav button[data-tab]").forEach(btn=>{
  btn.addEventListener("click",()=>{
    document.querySelectorAll("nav button[data-tab]").forEach(b=>b.classList.remove("active"));
    document.querySelectorAll(".tab").forEach(t=>t.classList.remove("active"));
    btn.classList.add("active");
    document.getElementById("tab-"+btn.dataset.tab).classList.add("active");
  });
});

function toast(msg){
  const el=document.getElementById("toast");
  el.textContent=msg;
  el.classList.add("show");
  clearTimeout(window.__tt);
  window.__tt=setTimeout(()=>el.classList.remove("show"),2200);
}

async function apiPost(path, payload){
  const res = await fetch(path,{
    method:"POST",
    headers:{"Content-Type":"application/json","X-UI-CSRF":CSRF},
    body:JSON.stringify(payload||{})
  });
  const data = await res.json().catch(()=>({}));
  if(!res.ok) throw new Error(data.error || ("HTTP "+res.status));
  return data;
}

function copyField(id){
  const el=document.getElementById(id);
  if(!el.value) return;
  navigator.clipboard.writeText(el.value).then(()=>toast("Skopiowano"));
}

function toggleToken(){
  const el=document.getElementById("tokVal");
  el.type = el.type==="password" ? "text" : "password";
}

function fmtBytes(b){
  if(!b) return "0 B";
  const u=["B","KB","MB","GB","TB"];
  let i=0, v=b;
  while(v>=1024 && i<u.length-1){v/=1024;i++;}
  return v.toFixed(i>1?1:0)+" "+u[i];
}

function fmtUptime(s){
  const h=Math.floor(s/3600), m=Math.floor((s%3600)/60), sec=s%60;
  if(h>0) return h+"g "+m+"m";
  if(m>0) return m+"m "+sec+"s";
  return sec+"s";
}

function esc(s){
  return String(s).replace(/&/g,"&amp;").replace(/</g,"&lt;").replace(/>/g,"&gt;");
}

async function refresh(){
  try{
    const res = await fetch("/pair/api/status",{cache:"no-store"});
    if(!res.ok) return;
    const d = await res.json();
    document.getElementById("devName").textContent = d.device_name || "PCRemote";
    document.getElementById("uptimeSub").textContent = "Działa od " + fmtUptime(d.uptime_seconds||0) + " · Port " + d.port;
    const c = d.connected_clients || 0;
    document.getElementById("txtClients").textContent = c === 1 ? "1 telefon" : c + " telefonów";
    document.getElementById("mConn").textContent = String(c);

    const st = d.stats || {};
    const cpu = Math.round(st.cpu_percent||0);
    const ram = Math.round(st.ram_percent||0);
    document.getElementById("mCpu").textContent = cpu+"%";
    document.getElementById("bCpu").style.width = cpu+"%";
    document.getElementById("mRam").textContent = ram+"%";
    document.getElementById("bRam").style.width = ram+"%";
    document.getElementById("mDisk").textContent = fmtBytes(st.disk_free_bytes||0);
    const dUsed = (st.disk_total_bytes||0) - (st.disk_free_bytes||0);
    const dPct = st.disk_total_bytes ? Math.round(dUsed*100/st.disk_total_bytes) : 0;
    document.getElementById("bDisk").style.width = dPct+"%";
    document.getElementById("mBat").textContent = st.has_battery ? ("Bateria "+st.battery_percent+"%" + (st.charging?" (ładowanie)":"")) : "Zasilanie sieciowe";

    const dot = document.getElementById("dotTunnel");
    const txt = document.getElementById("txtTunnel");
    dot.className = "dot";
    let label = "Tunel wyłączony";
    if(d.tunnel_status==="running"){dot.classList.add("ok");label="Internet aktywny";}
    else if(d.tunnel_status==="starting"){dot.classList.add("warn");label="Łączenie tunelu...";}
    else if(d.tunnel_status==="missing"){dot.classList.add("err");label="Brak cloudflared";}
    else if(d.tunnel_status==="error"){dot.classList.add("err");label="Błąd tunelu";}
    txt.textContent = label;
    document.getElementById("ctrlTunnelBadge").textContent = label;
    document.getElementById("ctrlTunnelInfo").textContent = d.tunnel_url || d.tunnel_error || "Oczekiwanie na adres...";
    document.getElementById("ctrlLanBadge").textContent = d.lan_url ? "Aktywne" : "Wyłączone";
    document.getElementById("ctrlLanInfo").textContent = d.lan_url || "Uruchom z --lan=true";
    document.getElementById("cfgPath").textContent = d.config_path || "";

    const errBox = document.getElementById("tunnelErr");
    if(d.tunnel_error){
      errBox.style.display="block";
      errBox.textContent=d.tunnel_error;
    }else{
      errBox.style.display="none";
    }

    document.getElementById("netUrl").value = d.tunnel_url || "Oczekiwanie na adres...";
    document.getElementById("lanUrl").value = d.lan_url || "Wyłączone";
    document.getElementById("tokVal").value = d.token || "";
    document.getElementById("pairCode").value = d.pair_code || "";

    if(d.qr_svg && d.qr_svg !== lastQR){
      lastQR = d.qr_svg;
      document.getElementById("qrBox").innerHTML = d.qr_svg;
    }

    autoStartOn = !!d.auto_start;
    const ab = document.getElementById("btnAutoStart");
    ab.textContent = autoStartOn ? "Włączone" : "Wyłączone";
    ab.className = autoStartOn ? "btn" : "btn sec";

    if(!settingsLoaded){
      settingsLoaded = true;
      document.getElementById("setDeviceName").value = d.device_name || "";
      document.getElementById("setStreamMode").value = d.stream_mode || "smooth";
      document.getElementById("setTunnelMode").value = d.tunnel_mode || "quick";
      document.getElementById("setTunnelToken").value = d.tunnel_token || "";
      document.getElementById("setPublicUrl").value = d.public_url || "";
    }

    const lb = document.getElementById("logsBox");
    const items = d.logs || [];
    lb.innerHTML = items.map(e=>'<div class="log-line '+esc(e.level)+'"><span class="t">['+esc(e.time)+']</span><span class="m">'+esc(e.message)+'</span></div>').join("");
    lb.scrollTop = lb.scrollHeight;
  }catch(_){}
}

async function restartTunnel(){
  try{ await apiPost("/pair/api/tunnel/restart"); toast("Restartowanie tunelu..."); refresh(); }
  catch(e){ toast(e.message); }
}
async function stopTunnel(){
  try{ await apiPost("/pair/api/tunnel/stop"); toast("Zatrzymano tunel"); refresh(); }
  catch(e){ toast(e.message); }
}
async function resetToken(){
  if(!confirm("Wygenerować nowy token? Rozłączy to wszystkie telefony.")) return;
  try{ await apiPost("/pair/api/token/reset"); toast("Nowy token wygenerowany"); refresh(); }
  catch(e){ toast(e.message); }
}
async function releaseInputs(){
  try{ await apiPost("/pair/api/release"); toast("Zwolniono klawisze i mysz"); }
  catch(e){ toast(e.message); }
}
async function disconnectAll(){
  try{ await apiPost("/pair/api/disconnect"); toast("Rozłączono telefony"); refresh(); }
  catch(e){ toast(e.message); }
}
async function toggleAutoStart(){
  try{ await apiPost("/pair/api/autostart",{enabled:!autoStartOn}); toast(!autoStartOn?"Autostart włączony":"Autostart wyłączony"); refresh(); }
  catch(e){ toast(e.message); }
}
async function saveGeneral(){
  try{
    await apiPost("/pair/api/device",{device_name:document.getElementById("setDeviceName").value});
    settingsLoaded=false;
    toast("Zapisano nazwę");
    refresh();
  }catch(e){ toast(e.message); }
}
async function saveStreamMode(){
  try{
    await apiPost("/pair/api/stream",{mode:document.getElementById("setStreamMode").value});
    settingsLoaded=false;
    toast("Zmieniono tryb płynności ekranu");
    refresh();
  }catch(e){ toast(e.message); }
}
async function saveTunnel(){
  try{
    await apiPost("/pair/api/tunnel/save",{
      mode:document.getElementById("setTunnelMode").value,
      tunnel_token:document.getElementById("setTunnelToken").value,
      public_url:document.getElementById("setPublicUrl").value
    });
    settingsLoaded=false;
    toast("Zapisano i zrestartowano tunel");
    refresh();
  }catch(e){ toast(e.message); }
}
async function clearLogs(){
  try{ await apiPost("/pair/api/logs/clear"); refresh(); }
  catch(e){ toast(e.message); }
}
async function quitApp(){
  if(!confirm("Zamknąć całkowicie PCRemote na komputerze?")) return;
  try{ await apiPost("/pair/api/quit"); document.body.innerHTML="<div style='margin:auto;text-align:center;color:#94a3b8'><h2>PCRemote został zamknięty</h2></div>"; }
  catch(e){ toast(e.message); }
}

refresh();
setInterval(refresh, 2000);
</script>
</body>
</html>`
}
