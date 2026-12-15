package main

// The page layout, its styles and script, and the page templates.

const layout = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Voxcensus</title>
<link rel="icon" href="data:,">
<script>(function(){try{var t=localStorage.getItem('theme');if(t)document.documentElement.dataset.theme=t;}catch(e){}})();</script>
<style>
:root{color-scheme:light;--bg:#f4f5f7;--fg:#1c1f24;--card:#fff;--line:#eceef2;--field:#fff;--edge:#c3c8d0;--dim:#6a717c;--link:#0b5bd3;
--btn:#0b5bd3;--btnfg:#fff;--tag:#e3e8f0;--good:#d8f1df;--bad:#fbdcdc;--warn:#fdecc8;--added:#e4f6e8;--danger:#b3261e;--dangeredge:#e3a5a1;--shadow:#0002;--bar:#0b3d91;--barfg:#fff;--toast:#1c1f24;--toastfg:#fff}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){color-scheme:dark;--bg:#14161a;--fg:#e6e8eb;--card:#1e2126;--line:#2b2f36;--field:#262a31;--edge:#3b414a;--dim:#9aa3af;--link:#7ab0ff;
--btn:#2f6fe0;--btnfg:#fff;--tag:#2b3340;--good:#1f4a2c;--bad:#5a2323;--warn:#5a4519;--added:#1c3a26;--danger:#ff8f86;--dangeredge:#6b3a37;--shadow:#0006;--bar:#101a2b;--barfg:#e6edf7;--toast:#e6e8eb;--toastfg:#14161a}}
:root[data-theme=dark]{color-scheme:dark;--bg:#14161a;--fg:#e6e8eb;--card:#1e2126;--line:#2b2f36;--field:#262a31;--edge:#3b414a;--dim:#9aa3af;--link:#7ab0ff;
--btn:#2f6fe0;--btnfg:#fff;--tag:#2b3340;--good:#1f4a2c;--bad:#5a2323;--warn:#5a4519;--added:#1c3a26;--danger:#ff8f86;--dangeredge:#6b3a37;--shadow:#0006;--bar:#101a2b;--barfg:#e6edf7;--toast:#e6e8eb;--toastfg:#14161a}
body{font:15px/1.45 system-ui,sans-serif;margin:0;background:var(--bg);color:var(--fg)}
main{max-width:1040px;margin:0 auto;padding:16px} h1{font-size:21px} h2{font-size:17px;margin:22px 0 8px}
header.bar{background:var(--bar);color:var(--barfg);box-shadow:0 1px 3px var(--shadow)} .bar-in{max-width:1040px;margin:0 auto;padding:10px 16px;display:flex;gap:16px;align-items:center;flex-wrap:wrap}
.brand{font-size:20px;font-weight:700;letter-spacing:.3px;color:var(--barfg)} .spacer{flex:1}
nav{display:flex;gap:16px;align-items:center;flex-wrap:wrap} nav a{color:var(--barfg);opacity:.9} nav a:hover{opacity:1;text-decoration:underline}
button.barbtn{background:transparent;color:var(--barfg);border:1px solid #ffffff66}
a{color:var(--link);text-decoration:none}
.card{background:var(--card);border-radius:10px;padding:14px 16px;margin:12px 0;box-shadow:0 1px 2px var(--shadow)}
input,select,button{font:inherit;padding:6px 9px;border:1px solid var(--edge);border-radius:6px;background:var(--field);color:var(--fg)}
input[type=text],input[type=url]{min-width:260px} input[type=number]{width:70px}
button{cursor:pointer;background:var(--btn);color:var(--btnfg);border-color:var(--btn)}
button.danger{background:transparent;color:var(--danger);border-color:var(--dangeredge)} button.plain{background:transparent;color:var(--fg);border-color:var(--edge)}
button:disabled{opacity:.55;cursor:wait}
audio{height:34px;vertical-align:middle;width:300px} .dim{color:var(--dim)} .row{display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin:6px 0}
.tag{display:inline-block;padding:1px 8px;border-radius:10px;background:var(--tag);font-size:12px} .bad{background:var(--bad)} .good{background:var(--good)} .warn{background:var(--warn)}
details{margin:8px 0} table{border-collapse:collapse;width:100%} td{padding:6px 8px;border-top:1px solid var(--line);vertical-align:middle}
tr.added td{background:var(--added)} tr.playing td{outline:2px solid var(--link);outline-offset:-2px} dialog{border:1px solid var(--edge);border-radius:12px;background:var(--card);color:var(--fg);max-width:560px} dialog::backdrop{background:#0008} form.inline{display:inline;margin:0} footer{color:var(--dim);font-size:12px;margin-top:24px}
#toasts{position:fixed;right:16px;bottom:16px;display:flex;flex-direction:column;gap:8px;z-index:50;max-width:min(420px,calc(100vw - 32px))}
.toast{background:var(--toast);color:var(--toastfg);border-radius:8px;padding:10px 12px;box-shadow:0 4px 14px #0005;display:flex;gap:10px;align-items:center;flex-wrap:wrap;border-left:5px solid #4aa3ff}
.toast.good{border-left-color:#3fb950} .toast.bad{border-left-color:#f85149} .toast.warn{border-left-color:#d29922}
.toast a{color:inherit;text-decoration:underline;font-weight:600} .toast .x{margin-left:auto;background:transparent;border:0;color:inherit;font-size:18px;line-height:1;padding:0 2px;opacity:.7}
.toast progress{width:100%}
.bulk{display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin:8px 0;padding:8px 0;border-bottom:1px solid var(--line)}
pre.log{margin:0;white-space:pre-wrap;font:12.5px/1.5 ui-monospace,monospace;color:var(--fg)} .logrow{display:flex;gap:10px}.logrow time{color:var(--dim);flex:none}
</style><body data-active="{{if .Active}}1{{end}}"><header class="bar"><div class="bar-in">
<a class="brand" href="/">Voxcensus</a>
<nav><a href="/">Recordings</a><a href="/add">Add</a><a href="/queue">Queue<span id="queue-count" data-live>{{if .QueueLen}} ({{.QueueLen}}){{end}}</span></a><a href="/library">Library</a></nav>
<span class="spacer"></span><button class="barbtn" id="theme" type="button"></button></div></header><main>
<div id="setup" class="card" hidden><b id="setup-title">Getting ready</b>
<progress id="setup-bar" max="100" style="width:100%"></progress>
<div class="dim" id="setup-text"></div>
<div class="dim">You can add recordings now; they will wait in the queue and start when this finishes.</div></div>
<div id="page">{{block "body" .}}{{end}}</div><footer>Speech models run on the <span id="provider">{{.Provider}}</span>.{{if .RepoURL}} &middot; <a href="{{.RepoURL}}">Voxcensus on GitHub</a>{{end}}</footer></main>
<div id="toasts" aria-live="polite"></div>
<dialog id="matches"><h2 id="matches-title"></h2><div id="matches-body"></div>
<div class="row"><button class="plain" type="button" id="matches-close">Close</button></div></dialog>
<script>
(function(){
var root=document.documentElement, store=window.localStorage||{getItem:function(){return null},setItem:function(){},removeItem:function(){}};
function esc(x){return String(x).replace(/[&<>"]/g,function(c){return{'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c];});}

// Theme follows the device until toggled, then the choice is remembered.
var dark=window.matchMedia&&window.matchMedia('(prefers-color-scheme: dark)');
function effective(){var t=store.getItem('theme');return t||(dark&&dark.matches?'dark':'light');}
var tb=document.getElementById('theme');
function showTheme(){tb.textContent=effective()==='dark'?'Light mode':'Dark mode';}
tb.addEventListener('click',function(){var n=effective()==='dark'?'light':'dark';store.setItem('theme',n);root.dataset.theme=n;showTheme();});
if(dark&&dark.addEventListener)dark.addEventListener('change',function(){if(!store.getItem('theme'))showTheme();});
showTheme();

// Times are shown in the browser's time zone.
function times(scope){(scope||document).querySelectorAll('time[data-t]').forEach(function(t){var s=parseFloat(t.dataset.t);if(!s){t.textContent='';return;}
var d=new Date(s*1000);t.textContent=t.dataset.f==='clock'?d.toLocaleTimeString([], {hour:'2-digit',minute:'2-digit',second:'2-digit'}):d.toLocaleString([], {day:'numeric',month:'short',hour:'2-digit',minute:'2-digit'});});}
times();

// Toasts.
var tbox=document.getElementById('toasts');
function toast(t){var d=document.createElement('div');d.className='toast '+(t.level||'');
d.innerHTML='<span>'+esc(t.text)+'</span>'+(t.link?'<a href="'+esc(t.link)+'">'+esc(t.linkText||'View')+'</a>':'')+'<button class="x" type="button" aria-label="Dismiss">×</button>';
function close(){if(d.parentNode)d.parentNode.removeChild(d);}
d.querySelector('.x').addEventListener('click',close);tbox.appendChild(d);if(!t.sticky)setTimeout(close,t.level==='bad'?14000:9000);d.close=close;return d;}

// Forms marked data-ajax are submitted in the background and answered with a toast.
document.addEventListener('submit',function(e){var f=e.target;if(!f.matches||!f.matches('form[data-ajax]'))return;e.preventDefault();
if(f.dataset.confirm&&!confirm(f.dataset.confirm))return;send(f,e.submitter);});
function send(f,submitter){var fd=new FormData(f);if(submitter&&submitter.name)fd.append(submitter.name,submitter.value);
var hasFile=false,fname='';f.querySelectorAll('input[type=file]').forEach(function(i){if(i.files&&i.files.length){hasFile=true;fname=i.files[0].name;}});
var xhr=new XMLHttpRequest();xhr.open('POST',f.getAttribute('action'));xhr.setRequestHeader('X-Requested-With','fetch');xhr.setRequestHeader('Accept','application/json');
var buttons=f.querySelectorAll('button');buttons.forEach(function(b){b.disabled=true;});
var up=null,bar=null;
if(hasFile){up=toast({text:'Uploading '+fname,sticky:true});bar=document.createElement('progress');bar.max=100;bar.value=0;up.appendChild(bar);
xhr.upload.onprogress=function(ev){if(ev.lengthComputable)bar.value=Math.round(100*ev.loaded/ev.total);};}
xhr.onload=function(){buttons.forEach(function(b){b.disabled=false;});if(up)up.close();var r={};try{r=JSON.parse(xhr.responseText);}catch(x){}
if(r.toast)toast(r.toast);else if(xhr.status>=400)toast({text:'Something went wrong ('+xhr.status+')',level:'bad'});
if(xhr.status<400){if(r.reset){f.reset();var b=f.closest('#page')&&document.getElementById('browser');}
(r.remove||[]).forEach(function(sel){document.querySelectorAll(sel).forEach(function(n){n.remove();});});
if(r.redirect){location.href=r.redirect;return;}livePoll(true);}};
xhr.onerror=function(){buttons.forEach(function(b){b.disabled=false;});if(up)up.close();toast({text:'Could not reach the server',level:'bad'});};
xhr.send(hasFile?fd:new URLSearchParams(fd));}

// Bulk actions on the clips of a voice.
document.addEventListener('click',function(e){var a=e.target.closest&&e.target.closest('[data-checkall]');if(!a)return;
document.querySelectorAll('input[name=ids]').forEach(function(c){c.checked=a.checked;});});

// Server folder picker on the Add page.
var browser=document.getElementById('browser');
function openDir(url){fetch(url,{headers:{'X-Requested-With':'fetch'}}).then(function(r){return r.text();}).then(function(h){browser.innerHTML=h;});}
if(browser)openDir('/browse?fragment=1');
document.addEventListener('click',function(e){var a=e.target.closest&&e.target.closest('#browser a[data-dir]');if(!a)return;e.preventDefault();openDir(a.getAttribute('href')+'&fragment=1');});

// First-start download progress.
var box=document.getElementById('setup'), bar2=document.getElementById('setup-bar');
function setup(){fetch('/api/status').then(function(r){return r.json();}).then(function(st){
if(st.ready){box.hidden=true;var pv=document.getElementById('provider');if(pv&&st.provider)pv.textContent=st.provider==='cuda'?'GPU':'CPU';return;}
box.hidden=false;
document.getElementById('setup-title').textContent=st.state==='failed'?'The speech models could not be set up':'Getting ready (first start only)';
if(st.percent>=0){bar2.value=st.percent;}else{bar2.removeAttribute('value');}
var t=st.message||'';if(st.total_mb>0){t+=' — '+st.done_mb+' of '+st.total_mb+' MB ('+st.percent+'%)';}
if(st.error){t+=' '+st.error;}
document.getElementById('setup-text').textContent=t;setTimeout(setup,1500);}).catch(function(){setTimeout(setup,3000);});}
setup();

// Live updates: fetch the page again and swap in the parts that changed, without reloading.
var timer=null;
function applyLive(doc){
var cur=document.getElementById('job-root'),nxt=doc.getElementById('job-root');
if(cur&&nxt&&cur.dataset.state!==nxt.dataset.state){document.getElementById('page').innerHTML=doc.getElementById('page').innerHTML;}
else{doc.querySelectorAll('tr[data-clip]').forEach(function(nr){var or=document.querySelector('tr[data-clip="'+nr.dataset.clip+'"]');
if(or&&or.className.replace(' playing','')!==nr.className){var wasPlaying=or.classList.contains('playing');or.className=nr.className+(wasPlaying?' playing':'');
if(or.children[2]&&nr.children[2])or.children[2].innerHTML=nr.children[2].innerHTML;var cb=or.querySelector('input[type=checkbox]');if(cb&&nr.classList.contains('added'))cb.checked=false;}});}
doc.querySelectorAll('[data-live]').forEach(function(n){var o=document.getElementById(n.id);if(o&&o.innerHTML!==n.innerHTML)o.innerHTML=n.innerHTML;});
document.body.dataset.active=doc.body.dataset.active;times();}
function livePoll(now){if(timer){clearTimeout(timer);timer=null;}if(document.hidden&&!now){return later();}
fetch(location.pathname+location.search,{cache:'no-store'}).then(function(r){return r.text();}).then(function(html){
applyLive(new DOMParser().parseFromString(html,'text/html'));later();}).catch(later);}
function later(){timer=setTimeout(livePoll,document.body.dataset.active==='1'?2500:12000);}
document.addEventListener('visibilitychange',function(){if(!document.hidden)livePoll(true);});
later();

// Notices from finished work.
var lastNotice=sessionStorage.getItem('lastNotice');
function notices(){fetch('/api/notices?after='+(lastNotice===null?'latest':lastNotice)).then(function(r){return r.json();}).then(function(d){
if(lastNotice!==null){(d.items||[]).forEach(function(n){toast(n);});}
lastNotice=String(d.items&&d.items.length?d.items[d.items.length-1].id:d.latest);sessionStorage.setItem('lastNotice',lastNotice);
setTimeout(notices,document.hidden?15000:3000);}).catch(function(){setTimeout(notices,8000);});}
notices();

// Play all: one clip after another, with the one playing highlighted.
var player=new Audio(), list=[], at=-1, btn=null;
function mark(on){var rows=document.querySelectorAll('tr[data-clip]');rows.forEach(function(r){r.classList.toggle('playing',on&&r.dataset.clip===list[at]);});
var p=document.querySelector('tr.playing');if(p){var d=p.closest('details');if(d)d.open=true;if(p.scrollIntoView)p.scrollIntoView({block:'nearest'});}}
function stop(){player.pause();mark(false);if(btn&&btn.isConnected){btn.textContent=btn.dataset.label;}btn=null;list=[];at=-1;}
var warm=new Audio();warm.preload='auto';
function next(){at++;if(at>=list.length){stop();return;}player.src=list[at];player.play();mark(true);if(at+1<list.length){warm.src=list[at+1];}if(btn)btn.textContent='Stop ('+(at+1)+' of '+list.length+')';}
player.addEventListener('ended',next);
document.addEventListener('click',function(e){var b=e.target.closest&&e.target.closest('button.playall');if(!b)return;
if(!b.dataset.label)b.dataset.label=b.textContent;
var same=btn&&btn.dataset.clips===b.dataset.clips;stop();if(same)return;list=JSON.parse(b.dataset.clips);btn=b;next();});
document.addEventListener('click',function(e){if(e.target.closest&&e.target.closest('button.skip')&&btn)next();});

// "All voices" dialog.
var dlg=document.getElementById('matches');
document.getElementById('matches-close').addEventListener('click',function(){dlg.close();});
document.addEventListener('click',function(e){var b=e.target.closest&&e.target.closest('button.showall');if(!b)return;
fetch('/job/'+b.dataset.job+'/matches/'+b.dataset.label).then(function(r){return r.json();}).then(function(list){
document.getElementById('matches-title').textContent='Voice '+b.dataset.number+': how like each library voice';
var h='<table>';list.forEach(function(m){h+='<tr><td>'+esc(m.name)+'</td><td style="width:45%"><progress max="100" value="'+m.percent+'" style="width:100%"></progress></td><td>'+m.percent+'%</td>'
+'<td><button type="button" class="plain pick" data-name="'+esc(m.name)+'">Choose</button></td></tr>';});
document.getElementById('matches-body').innerHTML=h+'</table>';
document.querySelectorAll('#matches-body .pick').forEach(function(p){p.addEventListener('click',function(){
var card=b.closest('.card'),sel=card.querySelector('select[name=existing]');sel.value=p.dataset.name;card.querySelector('input[name=new_name]').value='';dlg.close();});});
dlg.showModal();});});
})();
</script></body></html>`

const queuePanel = `{{define "queue"}}<div id="queue-live" data-live>{{if .Queue}}<div class="card"><table>
{{range $i, $q := .Queue}}<tr><td style="width:3em">{{if eq $q.Status "running"}}<span class="tag">now</span>{{else}}<span class="dim">#{{$i}}</span>{{end}}</td>
<td><a href="{{$q.Link}}">{{$q.Title}}</a><div class="dim">{{$q.Type}} &middot; {{$q.Detail}}</div></td>
<td style="text-align:right">{{if ne $q.Status "running"}}{{if gt $i 1}}<form class="inline" data-ajax method="post" action="/queue/{{$q.Kind}}/{{$q.ID}}/top"><button class="plain">Do next</button></form> {{end}}{{end}}
<form class="inline" data-ajax method="post" action="/queue/{{$q.Kind}}/{{$q.ID}}/cancel"><button class="danger">{{if eq $q.Status "running"}}Stop{{else}}Cancel{{end}}</button></form></td></tr>{{end}}
</table></div>{{end}}</div>{{end}}`

const historyPanel = `{{define "history"}}<div id="history-live" data-live>{{if .History}}<div class="card"><table>
{{range .History}}<tr><td style="width:9em" class="dim"><time data-t="{{.Finished}}"></time></td>
<td><a href="{{.Link}}">{{.Title}}</a><div class="dim">{{.Type}}</div></td>
<td><span class="tag {{if eq .Status "failed"}}bad{{else if eq .Status "cancelled"}}warn{{else}}good{{end}}">{{.Status}}</span>{{if eq .Status "failed"}}<div class="dim">{{.Detail}}</div>{{end}}</td>
<td style="text-align:right">{{if or (eq .Status "failed") (eq .Status "cancelled")}}<form class="inline" data-ajax method="post" action="/retry/{{.Kind}}/{{.ID}}"><button class="plain">Try again</button></form>{{end}}</td></tr>{{end}}
</table></div>{{else}}<div class="card dim">Nothing has finished yet.</div>{{end}}</div>{{end}}`

const (
	tRecordings = `{{define "body"}}<div id="job-root" data-state="recordings"><h1>Recordings</h1>
{{template "queue" .}}
<div class="card"><table id="recent-live" data-live>
{{range .Jobs}}<tr><td><a href="/job/{{.ID}}">{{.Name}}</a></td><td><span class="tag {{.Class}}">{{.Status}}</span> <span class="dim">{{.Detail}}</span></td></tr>
{{else}}<tr><td class="dim">None yet. Use <a href="/add">Add</a> to start.</td></tr>{{end}}</table></div></div>{{end}}`

	tAdd = `{{define "body"}}<div id="job-root" data-state="add"><h1>Add</h1>
<p class="dim">Voxcensus downloads the audio, separates the voices, and lets you pick which to keep. Clear speech without music gives the best clips. Only keep voices you have permission to copy.</p>
<div class="card"><h2 style="margin-top:0">From a link</h2>
<form class="row" data-ajax data-reset method="post" action="/add"><input type="url" name="url" placeholder="Paste a YouTube (or other video) link" size="50" required><button>Add</button></form></div>
<div class="card"><h2 style="margin-top:0">Upload a file</h2>
<form class="row" data-ajax data-reset method="post" action="/add" enctype="multipart/form-data"><input type="file" name="file" accept="audio/*,video/*" required><button>Upload</button></form></div>
<div class="card"><h2 style="margin-top:0">Choose a file on the server</h2><div id="browser" class="dim">Loading…</div></div></div>{{end}}`

	tBrowseFragment = `{{define "browse"}}<div class="dim">Showing {{.Where}} (read-only)</div><table>
{{if .Up}}<tr><td colspan="3"><a data-dir href="/browse?path={{.Up}}">&larr; up</a></td></tr>{{end}}
{{range .Dirs}}<tr><td colspan="3"><a data-dir href="/browse?path={{.Path}}">{{.Name}}/</a></td></tr>{{end}}
{{range .Files}}<tr><td>{{.Name}}</td><td class="dim">{{.Size}}</td><td style="text-align:right"><form class="inline" data-ajax method="post" action="/add"><input type="hidden" name="hostpath" value="{{.RawPath}}"><button>Add</button></form></td></tr>{{end}}
{{if not .Dirs}}{{if not .Files}}<tr><td class="dim">No folders or audio/video files here.</td></tr>{{end}}{{end}}</table>{{end}}`

	tBrowse = `{{define "body"}}<h1>Choose a file on the server</h1><div class="card">{{template "browse" .}}</div>{{end}}`

	tQueue = `{{define "body"}}<div id="job-root" data-state="queue"><h1>Queue</h1>
{{template "queue" .}}<div id="queue-empty" data-live>{{if not .Queue}}<div class="card dim">Nothing is running or waiting.</div>{{end}}</div>
<h2>History</h2>{{template "history" .}}</div>{{end}}`

	tItem = `{{define "body"}}<div id="job-root" data-state="item-{{.Item.Status}}"><p><a href="/queue">&larr; Queue</a></p>
<h1>{{.Item.Type}}</h1><p><a href="{{.Related}}">{{.Item.Title}}</a></p>
<div class="card" id="item-live" data-live><div class="row"><span class="tag {{if eq .Item.Status "failed"}}bad{{else if eq .Item.Status "cancelled"}}warn{{else if or (eq .Item.Status "done") (eq .Item.Status "ready")}}good{{end}}">{{.Item.Status}}</span>
<span class="dim">{{.Item.Detail}}</span></div>
<div class="dim">Added <time data-t="{{.Item.Created}}"></time>{{if .Item.Started}} &middot; started <time data-t="{{.Item.Started}}"></time>{{end}}{{if .Item.Finished}} &middot; finished <time data-t="{{.Item.Finished}}"></time>{{end}}</div>
<div class="row">{{if .Item.Active}}<form class="inline" data-ajax method="post" action="/queue/{{.Item.Kind}}/{{.Item.ID}}/cancel"><button class="danger">{{if eq .Item.Status "running"}}Stop{{else}}Cancel{{end}}</button></form>{{end}}
{{if or (eq .Item.Status "failed") (eq .Item.Status "cancelled")}}<form class="inline" data-ajax method="post" action="/retry/{{.Item.Kind}}/{{.Item.ID}}"><button>Try again</button></form>{{end}}</div></div>
<h2>Log</h2><div class="card" id="log-live" data-live>{{range .Events}}<div class="logrow"><time data-t="{{.At}}" data-f="clock"></time><pre class="log">{{.Text}}</pre></div>{{else}}<span class="dim">Nothing logged yet.</span>{{end}}</div></div>{{end}}`

	tRunning = `{{define "body"}}<div id="job-root" data-state="{{.Status}}"><h1>{{.Name}}</h1>
{{if .Link}}<p class="dim"><a href="{{.Link}}">{{.Link}}</a></p>{{end}}
<div class="card" id="job-live" data-live><span class="tag">{{.Status}}</span> {{.Detail}}{{if .Waiting}} <span class="dim">(place {{.Position}} in the queue)</span>{{end}}
<div class="dim"><a href="/queue/job/{{.ID}}">Log</a></div></div>
{{template "queue" .}}</div>{{end}}`

	tFailed = `{{define "body"}}<div id="job-root" data-state="{{.Status}}"><h1>{{.Name}}</h1>{{if .Link}}<p class="dim"><a href="{{.Link}}">{{.Link}}</a></p>{{end}}
<div class="card"><span class="tag bad">{{.Status}}</span> {{.Error}}<div class="dim"><a href="/queue/job/{{.ID}}">Log</a></div></div>
<form class="inline" data-ajax method="post" action="/retry/job/{{.ID}}"><button>Try again</button></form>
<form class="inline" data-ajax data-confirm="Remove this recording?" method="post" action="/job/{{.ID}}/delete"><button class="danger">Remove</button></form></div>{{end}}`

	tReady = `{{define "body"}}<div id="job-root" data-state="ready"><h1>{{.Name}}</h1>
{{if .Link}}<p class="dim"><a href="{{.Link}}">{{.Link}}</a> &middot; <a href="/queue/job/{{.ID}}">Log</a></p>{{else}}<p class="dim"><a href="/queue/job/{{.ID}}">Log</a></p>{{end}}
<div class="card"><form class="row" data-ajax method="post" action="/job/{{.ID}}/redetect"><b>Voice detection</b>
<label class="dim">cutoff <input type="number" name="cutoff" min="5" max="95" step="5" value="{{.Cutoff}}">%</label>
<button class="plain">Find the voices again</button>
<button class="plain" name="step" value="-10" title="Tell similar voices apart more readily">Split more</button>
<button class="plain" name="step" value="10" title="Treat similar voices as one person">Merge more</button></form>
<div class="dim">Lower the cutoff if a voice has more than one person in it. Raise it if one person was split into several voices. Clips you have already filed stay filed.</div></div>
<p class="dim">{{len .Voices}} {{if eq (len .Voices) 1}}voice{{else}}voices{{end}} found. Clips already in the library are shaded green.</p>
{{range .Voices}}{{$v := .}}<div class="card"><h2>Voice {{.Number}} <span class="dim">&middot; {{.Length}} of clear speech, {{len .Clips}} clips<span id="added-{{.Label}}" data-live>{{if .AddedCount}} &middot; {{.AddedCount}} already in the library{{end}}</span></span></h2>
{{if .Closest}}<div class="row">{{range .Closest}}<span class="tag {{.Class}}">{{.Name}} {{.Percent}}%</span>{{end}}<span class="dim">closest library voices</span>
{{if .More}}<button type="button" class="plain showall" data-job="{{$.ID}}" data-label="{{.Label}}" data-number="{{.Number}}">All {{.LibraryCount}} voices</button>{{end}}</div>{{end}}
<div class="row"><button type="button" class="playall" data-clips="{{.PlayList}}">Play all {{len .Clips}} clips ({{.Length}})</button><button type="button" class="skip plain">Skip</button></div>
<div class="row"><audio controls preload="none" src="/job/{{$.ID}}/reel/{{.Label}}.wav"></audio><span class="dim">{{.ReelLength}} spread through the recording</span></div>
{{range .Samples}}<div class="row"><audio controls preload="none" src="/job/{{$.ID}}/audio/{{.File}}"></audio><span class="dim">best sample, {{.Length}}</span></div>{{end}}
<form data-ajax method="post" action="/job/{{$.ID}}/assign"><input type="hidden" name="label" value="{{.Label}}">
<details><summary>Choose individual clips ({{len .Clips}})</summary><table>
{{range .Clips}}<tr{{if .Added}} class="added"{{end}} data-clip="/job/{{$.ID}}/clip/{{$v.Label}}/{{.Index}}.wav"><td><label><input type="checkbox" name="clips" value="{{.Index}}"{{if not .Added}} checked{{end}}> {{.Length}}</label></td>
<td><audio controls preload="none" src="/job/{{$.ID}}/clip/{{$v.Label}}/{{.Index}}.wav"></audio></td>
<td class="dim">{{if .Added}}in <a href="/voice/{{.Added}}">{{.Added}}</a>{{else if .Best}}{{.Best}} {{.BestPercent}}%{{end}}</td>
<td>{{if .Link}}<a href="{{.Link}}">{{.At}}</a>{{else}}<span class="dim">{{.At}}</span>{{end}}</td></tr>{{end}}</table></details>
<div class="row"><select name="existing"><option value="">New voice named:</option>
{{range $.Names}}<option value="{{.}}"{{if eq . $v.Preselect}} selected{{end}}>{{.}}</option>{{end}}</select>
<input type="text" name="new_name" placeholder="Name for a new voice" maxlength="40"></div>
<div class="row"><label class="dim">Only clips at least <input type="number" name="min_sim" min="0" max="100" placeholder="%"> % like the chosen library voice</label>
<button>Add to library</button></div></form></div>{{end}}
<form data-ajax data-confirm="Remove this recording?" method="post" action="/job/{{.ID}}/delete"><button class="danger">Remove this recording</button></form></div>{{end}}`

	tLibrary = `{{define "body"}}<h1>Library</h1><div class="card"><table>
{{range .Voices}}<tr><td><a href="/voice/{{.Name}}">{{.Name}}</a></td><td>{{.Clips}} clips</td><td>{{.Length}}</td></tr>
{{else}}<tr><td class="dim">No voices yet</td></tr>{{end}}</table></div>{{end}}`

	tVoice = `{{define "body"}}<div id="job-root" data-state="voice"><h1>{{.Name}}</h1><p class="dim">{{len .Clips}} clips, {{.Length}} &middot; <a href="/voice/{{.Name}}/zip">download all</a></p>
<div class="card"><p class="dim">Each percentage shows how closely a clip matches the voice's average. A low one may be someone else, or noise. Tick clips to move or delete them.</p>
<div class="row"><button type="button" class="playall" data-clips="{{.PlayList}}">Play all {{len .Clips}} clips ({{.Length}})</button><button type="button" class="skip plain">Skip</button></div>
<form data-ajax method="post" action="/voice/{{.Name}}/clips">
<div class="bulk"><label><input type="checkbox" data-checkall> All</label>
<select name="to"><option value="">Move ticked clips to…</option>{{range .Others}}<option value="{{.}}">{{.}}</option>{{end}}</select>
<button name="action" value="move">Move</button>
<button class="danger" name="action" value="delete" type="submit" onclick="return confirm('Delete the ticked clips?')">Delete ticked</button></div>
<table id="clips-live">
{{range .Clips}}<tr data-clip="/clip/{{.ID}}.wav" data-id="{{.ID}}"><td style="width:2em"><input type="checkbox" name="ids" value="{{.ID}}"></td><td><audio controls preload="none" src="/clip/{{.ID}}.wav"></audio></td>
<td>{{.Text}}<div class="dim">{{.Length}} &middot; {{if .Link}}<a href="{{.Link}}">{{.Source}}</a>{{else}}{{.Source}}{{end}}</div></td>
<td><span class="tag {{.Class}}">{{.Percent}}%</span>{{if .Other}}<div class="dim">closer to {{.Other}} ({{.OtherPercent}}%)</div>{{end}}</td></tr>{{end}}</table></form></div>
<form data-ajax data-confirm="Delete this voice and all its clips?" method="post" action="/voice/{{.Name}}/delete"><button class="danger">Delete this voice</button></form></div>{{end}}`

	tMessage = `{{define "body"}}<p>{{.Message}} <a href="javascript:history.back()">Back</a></p>{{end}}`
)
