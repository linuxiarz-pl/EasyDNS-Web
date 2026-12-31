/* EasyDNS Web 0.1.2 — measured DNS traffic charts.
 * Data only from authenticated /ui/telemetry, sampled from native REST
 * /api/v1/stats. No Prometheus/Grafana, artificial points or backfill. */
(() => {
  'use strict';
  // The current look sets --chart-* in app.css; classic.css does not, so the
  // classic look keeps its own palette below.
  const css = getComputedStyle(document.documentElement);
  const token = name => css.getPropertyValue(name).trim();
  const modern = token('--chart-1') !== '';
  const themed = () => ({
    cyan:token('--chart-1'),amber:token('--chart-2'),green:token('--chart-3'),red:token('--chart-4'),purple:token('--chart-3'),
    grid:token('--chart-grid'),muted:token('--chart-ink'),cursor:token('--chart-cursor')
  });
  const PALETTE = modern ? themed() : {
    cyan:'#65d9ee',amber:'#f5b828',green:'#a4df9b',red:'#f08380',purple:'#bd9ae7',
    grid:'#2c3932',muted:'#91a49a',text:'#e6eee6',background:'#111614',cursor:'#97ad9a77'
  };
  // Four validated colours, then the same four with another dash: 16 servers
  // stay distinct without inventing colours nobody can tell apart.
  const DASHES = [[],[8,4],[2,3],[10,3,2,3]];
  const nodeColors = () => [PALETTE.cyan,PALETTE.amber,PALETTE.green,PALETTE.red];
  const NODE_COLORS = modern ? nodeColors() : [PALETTE.cyan,PALETTE.amber,PALETTE.green,PALETTE.purple,PALETTE.red,'#85a8ff','#e0bf9a','#75d3ad','#d9a6ce','#d1cc83','#b4d5e9','#b48c7e','#a5bb7f','#cc92a1','#8fb5b3','#c6bbd5'];
  const LEFT = modern ? 64 : 52;
  const TYPES = {
    queries:{series:[['recursiveRate','Recursive','amber'],['authoritativeRate','Authoritative','cyan']],splitKey:'queryRate',unit:'/s'},
    queryTotal:{series:[['queryRate','Total DNS traffic','cyan']],splitKey:'queryRate',unit:'/s'},
    responses:{series:[['noerror','NOERROR','cyan'],['nxdomain','NXDOMAIN','amber'],['servfail','SERVFAIL','red'],['refused','REFUSED','purple']],splitKey:'noerror',unit:'/s'},
    cache:{series:[['cacheHitRate','Cache hit','green']],splitKey:'cacheHitRate',unit:'%',range:[0,100]},
    latency:{series:[['p50ms','p50','cyan'],['p95ms','p95','amber'],['p99ms','p99','red']],splitKey:'p95ms',unit:'ms'},
    sources:{series:[['recursiveRate','Recursive','amber'],['authoritativeRate','Authoritative','cyan'],['cacheSourceRate','Cache','green'],['forwardRate','Forward',modern?'red':'purple']],splitKey:'recursiveRate',unit:'/s'},
    cacheTraffic:{series:[['cacheHitsRate','Cache hits','amber'],['cacheMissesRate','Cache misses','cyan']],splitKey:'cacheHitsRate',unit:'/s'},
    security:{series:[['blocked','Blocked','red'],['rateLimitedRate','Rate limited','amber']],splitKey:'blocked',unit:'/s'},
    blocked:{series:[['blocked','Blocked','red']],splitKey:'blocked',unit:'/s'},
    rateLimited:{series:[['rateLimitedRate','Rate limited','amber']],splitKey:'rateLimitedRate',unit:'/s'},
    nxdomain:{series:[['nxdomain','NXDOMAIN','amber']],splitKey:'nxdomain',unit:'/s'},
    servfail:{series:[['servfail','SERVFAIL','red']],splitKey:'servfail',unit:'/s'},
    refused:{series:[['refused','REFUSED','purple']],splitKey:'refused',unit:'/s'},
    cacheEntries:{series:[['cacheEntries','Entries','green']],splitKey:'cacheEntries',unit:''},
    cacheEvictions:{series:[['cacheEvictionsRate','Evictions','amber']],splitKey:'cacheEvictionsRate',unit:'/s'},
    errorRate:{series:[['errorRate','SERVFAIL + REFUSED','red']],splitKey:'errorRate',unit:'%'}
  };
  const RANGE_MS = {'15m':900000,'1h':3600000,'6h':21600000,'12h':43200000,'24h':86400000,'7d':604800000,'30d':2592000000};
  const container = document.querySelector('[data-metrics-mode]');
  const mode = container?.dataset.metricsMode || 'single';
  const canvases = [...document.querySelectorAll('canvas[data-dns-chart]')];
  if (!canvases.length) return;
  const page = location.pathname === '/metrics' ? 'metrics' : 'overview';
  const storeKey = `easydns-web-0.1.2:${page}:${mode}`;
  const toolbar = document.querySelector('[data-telemetry-toolbar]');
  const globalRange = toolbar?.querySelector('[data-global-range]');
  const globalStep = toolbar?.querySelector('[data-global-step]');
  const chartData = new Map();
  const hoverTime = new WeakMap();
  let requestNo = 0;
  let scrub = 1;
  let latestError = '';

  function loadPrefs() {
    try { return JSON.parse(localStorage.getItem(storeKey) || '{}'); } catch (_) { return {}; }
  }
  const preferences = loadPrefs() || {};
  if (RANGE_MS[preferences.range] && globalRange) globalRange.value = preferences.range;
  if (['auto','15s','30s','1m','5m','15m','1h'].includes(preferences.step) && globalStep) globalStep.value = preferences.step;
  const validRanges = new Set(['global',...Object.keys(RANGE_MS)]);
  const validSteps = new Set(['global','auto','15s','30s','1m','5m','15m','1h']);
  canvases.forEach(canvas => {
    const card = canvas.closest('.chart-card');
    const chart = canvas.dataset.dnsChart;
    if (!card || !TYPES[chart]) return;
    const opts = preferences.charts?.[chart];
    const range = card.querySelector('[data-chart-range]');
    const step = card.querySelector('[data-chart-step]');
    if (validRanges.has(opts?.range) && range) range.value = opts.range;
    if (validSteps.has(opts?.step) && step) step.value = opts.step;
    for (const select of [range,step]) select?.addEventListener('change',()=> { savePrefs();poll(); });
    const tooltip = document.createElement('div');
    tooltip.className = 'chart-tooltip';
    tooltip.hidden = true;
    card.append(tooltip);
    canvas.addEventListener('pointermove',ev=>{
      const rect=canvas.getBoundingClientRect();
      const {from,to} = chartData.get(canvas) || {};
      if (!from || !to) return;
      const px=ev.clientX-rect.left;
      hoverTime.set(canvas,from+(Math.max(LEFT,Math.min(rect.width-12,px))-LEFT)/(rect.width-LEFT-12)*(to-from));
      render(canvas);
    });
    canvas.addEventListener('pointerleave',()=>{
      hoverTime.delete(canvas);
      tooltip.hidden=true;
      render(canvas);
    });
  });
  function savePrefs() {
    const charts = {};
    for(const canvas of canvases) {
      const card=canvas.closest('.chart-card');
      charts[canvas.dataset.dnsChart] = {
        range:card?.querySelector('[data-chart-range]')?.value || 'global',
        step:card?.querySelector('[data-chart-step]')?.value || 'global'
      };
    }
    try {localStorage.setItem(storeKey,JSON.stringify({range:globalRange?.value || '24h',step:globalStep?.value || 'auto',charts}));} catch (_) {}
  }
  function choices(canvas) {
    const card=canvas.closest('.chart-card');
    const ownRange=card?.querySelector('[data-chart-range]')?.value || 'global';
    const ownStep=card?.querySelector('[data-chart-step]')?.value || 'global';
    const range = ownRange==='global' ? globalRange?.value || '24h' : ownRange;
    let step = ownStep==='global' ? globalStep?.value || 'auto' : ownStep;
    // Resolver-cache reads can be sparse even when authoritative QPS is high.
    // For the inherited Auto setting use a *measured* 1-minute bucket rather
    // than a series of undefined 15-second ratios (0 hits / 0 misses).
    // An explicitly selected 15 s interval is always respected.
    if (canvas.dataset.dnsChart==='cache' && ownStep==='global' && step==='auto' &&
        (range==='15m' || range==='1h')) step='1m';
    return {range,step};
  }
  function asPoints(samples,key) {
    return (Array.isArray(samples)?samples:[]).map(s=>{
      const time=Date.parse(s.time);
      const n=s[key];
      return {time,value:typeof n==='number' && Number.isFinite(n)?n:null};
    }).filter(p=>Number.isFinite(p.time));
  }
  function seriesFor(canvas) {
    const info=chartData.get(canvas);
    const type=TYPES[canvas.dataset.dnsChart];
    if(!info || !type) return [];
    const nodes=Array.isArray(info.data.nodes)?info.data.nodes:[];
    if(mode==='split' || (mode==='aggregate' && canvas.dataset.dnsChart==='latency')) {
      return nodes.map((node,i)=>({label:String(node.name || node.id || 'Server'),color:NODE_COLORS[i%NODE_COLORS.length],dash:modern?DASHES[Math.floor(i/4)%4]:[],points:asPoints(node.samples,type.splitKey)}));
    }
    return type.series.map(([key,label,color])=>({label,color:PALETTE[color],points:asPoints(info.data.samples,key)}));
  }
  function formatValue(v,unit) {
    if (unit==='%') return `${v.toFixed(v<1?2:1)}%`;
    if (Math.abs(v)>=10000) return `${Math.round(v).toLocaleString()}${unit}`;
    if (Math.abs(v)>=100) return `${v.toFixed(0)}${unit}`;
    if (Math.abs(v)>=10) return `${v.toFixed(1)}${unit}`;
    return `${v.toFixed(v===0?0:2)}${unit}`;
  }
  function timeLabel(milliseconds,range) {
    const remaining = Math.max(0,Math.round((1-range)*milliseconds/60000));
    if (remaining===0) return 'now';
    if (remaining>=2880) return `−${Math.round(remaining/1440)}d`;
    if (remaining>=60) return `−${Math.round(remaining/60)}h`;
    return `−${remaining}m`;
  }
  function render(canvas) {
    const info=chartData.get(canvas);
    const type=TYPES[canvas.dataset.dnsChart];
    if(!info || !type) return;
    const rect=canvas.getBoundingClientRect();
    const width=rect.width,height=rect.height;
    if(width<60 || height<60) return;
    const dpr=Math.min(2,window.devicePixelRatio || 1);
    canvas.width=Math.round(width*dpr);canvas.height=Math.round(height*dpr);
    const ctx=canvas.getContext('2d');if(!ctx) return;
    ctx.setTransform(dpr,0,0,dpr,0,0);
    ctx.clearRect(0,0,width,height);
    const p={left:LEFT,right:12,top:11,bottom:29};
    const w=width-p.left-p.right,h=height-p.top-p.bottom;
    const {from,to}=info;
    const span=Math.max(1000,to-from);
    const allSeries=seriesFor(canvas);
    const observed=allSeries.flatMap(s=>s.points.filter(point=>point.value!==null && point.time>=from && point.time<=to));
    let max=type.range?type.range[1]:observed.reduce((acc,point)=>Math.max(acc,point.value),0)*1.13;
    const min=type.range?type.range[0]:0;
    if(!Number.isFinite(max)||max<=min) max=min+1;
    const x=t=>p.left+w*(t-from)/span;
    const y=v=>p.top+h*(1-(v-min)/(max-min));
    ctx.font=modern?'13px '+token('--sans'):'10px ui-monospace,Consolas,monospace';ctx.lineWidth=1;
    ctx.textBaseline='middle';ctx.textAlign='right';
    const ticks=height<150?2:4;
    for(let i=0;i<=ticks;i++){
      const value=min+(max-min)*i/ticks,py=y(value);
      ctx.beginPath();ctx.setLineDash(modern?[]:[2,4]);ctx.strokeStyle=PALETTE.grid;
      ctx.moveTo(p.left,py);ctx.lineTo(width-p.right,py);ctx.stroke();
      ctx.fillStyle=PALETTE.muted;
      ctx.fillText(formatValue(value,type.unit),p.left-7,py);
    }
    ctx.setLineDash([]);ctx.textAlign='center';ctx.textBaseline='alphabetic';ctx.fillStyle=PALETTE.muted;
    for(const f of [0,.25,.5,.75,1]) ctx.fillText(timeLabel(span,f),p.left+w*f,height-8);
    if(observed.length===0) {
      ctx.font=(modern?'15px ':'11px ')+(token('--sans')||'sans-serif');ctx.fillStyle=PALETTE.muted;
      const hasSamples=allSeries.some(s=>s.points.some(p=>p.time>=from&&p.time<=to));
      const cacheWithoutLookups=canvas.dataset.dnsChart==='cache' && hasSamples;
      ctx.fillText(cacheWithoutLookups?'No defined resolver-cache ratio':'No measured values in this time range',width/2,height/2-5);
      ctx.font=(modern?'13px ':'10px ')+(token('--sans')||'sans-serif');
      ctx.fillText(cacheWithoutLookups?'No cache lookups, counter reset or missing polls':'No archived measurements for this period',width/2,height/2+(modern?16:12));
      return;
    }
    const maxGap=Math.max(37000,(info.data.stepSeconds||15)*2500);
    for(const s of allSeries){
      ctx.strokeStyle=s.color;ctx.lineWidth=modern?2:1.85;ctx.setLineDash(s.dash||[]);ctx.lineJoin='round';ctx.beginPath();
      let previous=null, valid=0,one=null;
      for(const point of s.points){
        if(point.value===null || point.time<from || point.time>to){previous=null;continue;}
        const px=x(point.time),py=y(point.value);
        if(!previous || point.time-previous.time>maxGap)ctx.moveTo(px,py);
        else ctx.lineTo(px,py);
        previous=point;valid++;one=point;
      }
      ctx.stroke();ctx.setLineDash([]);
      if(valid===1 && one){ctx.fillStyle=s.color;ctx.beginPath();ctx.arc(x(one.time),y(one.value),2.7,0,Math.PI*2);ctx.fill();}
    }
    const hover=hoverTime.get(canvas);
    if(!hover && scrub<1){
      const at=x(from+span*scrub);
      ctx.strokeStyle=PALETTE.cursor;ctx.lineWidth=1;ctx.beginPath();ctx.moveTo(at,p.top);ctx.lineTo(at,p.top+h);ctx.stroke();
    }
    const tooltip=canvas.closest('.chart-card')?.querySelector('.chart-tooltip');
    if(hover && tooltip){
      let nearest=null;
      for(const s of allSeries) for(const point of s.points) {
        if(point.value===null || point.time<from || point.time>to)continue;
        if(!nearest || Math.abs(point.time-hover)<Math.abs(nearest.time-hover))nearest=point;
      }
      if(!nearest) {tooltip.hidden=true;return;}
      const nearSeries=allSeries.flatMap(s=>{
        const match=s.points.find(q=>q.time===nearest.time && q.value!==null);
        return match?[{label:s.label,color:s.color,value:match.value}]:[];
      });
      tooltip.replaceChildren();
      const heading=document.createElement('strong');
      heading.textContent=new Date(nearest.time).toLocaleString('en-GB',{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',second:'2-digit'});
      tooltip.append(heading);
      for(const item of nearSeries){
        const row=document.createElement('div'),chip=document.createElement('i'),label=document.createElement('span'),value=document.createElement('b');
        chip.style.background=item.color;label.textContent=item.label;value.textContent=formatValue(item.value,type.unit);
        row.append(chip,label,value);tooltip.append(row);
      }
      const relX=x(nearest.time);
      tooltip.style.left=`${modern?canvas.offsetLeft+(relX>width/2?relX-235:relX+14):Math.max(8,Math.min(width-205,relX-70))}px`;
      tooltip.style.top=modern?'8px':'53px';tooltip.hidden=false;
      ctx.strokeStyle=PALETTE.cursor;ctx.lineWidth=1;ctx.beginPath();ctx.moveTo(relX,p.top);ctx.lineTo(relX,p.top+h);ctx.stroke();
    }
  }
  // The value shown beside a line: the latest, or the one at the time slider.
  function valueAt(points,info) {
    const measured=points.filter(q=>q.value!==null);
    if(scrub>=1||!info)return measured[measured.length-1];
    const at=info.from+(info.to-info.from)*scrub;
    const near=measured.reduce((best,q)=>!best||Math.abs(q.time-at)<Math.abs(best.time-at)?q:best,null);
    return near && Math.abs(near.time-at)<=Math.max(37000,(info.data.stepSeconds||15)*2500)?near:null;
  }
  function updateLegend(canvas) {
    const foot=canvas.closest('.chart-card')?.querySelector('[data-chart-legend]');
    if(!foot)return;
    const info=chartData.get(canvas);
    foot.replaceChildren();
    const series=seriesFor(canvas);
    for(const s of series){
      const label=document.createElement('span');label.textContent=s.label;
      if(!modern){
        const marker=document.createElement('span');marker.className='legend-dot';marker.style.background=s.color;
        foot.append(marker,label);
        continue;
      }
      const svg=document.createElementNS('http://www.w3.org/2000/svg','svg'),stroke=document.createElementNS('http://www.w3.org/2000/svg','path');
      svg.setAttribute('class','legend-line');svg.setAttribute('viewBox','0 0 24 10');svg.setAttribute('aria-hidden','true');
      for(const [k,v] of [['d','M0 5H24'],['stroke',s.color],['stroke-width','3'],['stroke-dasharray',(s.dash||[]).join(' ')]])stroke.setAttribute(k,v);
      svg.append(stroke);
      const last=valueAt(s.points,info),value=document.createElement('span');
      value.className='legend-value';value.textContent=last?formatValue(last.value,TYPES[canvas.dataset.dnsChart].unit):'no data';
      const item=document.createElement('span');item.className='legend-item';item.append(svg,label,value);foot.append(item);
    }
    const note=document.createElement('small');
    note.className='chart-sampling-note';
    const num=series.length?Math.max(...series.map(s=>s.points.length)):0;
    const sec=info?.data.stepSeconds || 15;
    const undefinedCount = series.reduce((n,s)=>n+s.points.filter(p=>p.value===null).length,0);
    const gaps = canvas.dataset.dnsChart==='cache' && undefinedCount
      ? ` · ${undefinedCount} undefined cache ratios (no lookups/reset)` : '';
    note.textContent=`${num} samples · ${sec<60?`${sec}s`:sec<3600?`${sec/60}min`:`${sec/3600}h`} buckets${gaps}${info?.data.error?' · API poll failed':''}`;
    foot.append(note);
  }
  async function poll() {
    const token=++requestNo;
    const combos=new Map();
    for(const canvas of canvases){
      const opts=choices(canvas);
      const key=`${opts.range}|${opts.step}`;
      if(!combos.has(key))combos.set(key,{...opts,canvases:[]});
      combos.get(key).canvases.push(canvas);
    }
    const responses=await Promise.all([...combos].map(async([key,opts])=>{
      try {
        const params=new URLSearchParams({mode,range:opts.range,step:opts.step});
        const response=await fetch(`/ui/telemetry?${params}`,{cache:'no-store',credentials:'same-origin',headers:{Accept:'application/json'}});
        if(!response.ok || !(response.headers.get('content-type')||'').includes('json'))throw Error(`HTTP ${response.status}`);
        const data=await response.json();
        if(mode!=='single' && data.mode!==mode)throw Error('Wrong scope');
        return [key,{data,opts}];
      }catch(err){ return [key,{error:String(err)}]; }
    }));
    if(token!==requestNo)return;
    const results=new Map(responses);
    let failures=0;
    for(const [key,opts] of combos){
      const entry=results.get(key);
      if(!entry || entry.error){failures++;continue;}
      const data=entry.data;
      const to=Date.parse(data.to);
      const from=Date.parse(data.from);
      for(const canvas of opts.canvases){
        chartData.set(canvas,{data,from:Number.isFinite(from)?from:Date.now()-RANGE_MS[opts.range],to:Number.isFinite(to)?to:Date.now()});
        updateLegend(canvas);
        render(canvas);
      }
    }
    latestError=failures?`${failures} chart ranges could not load` : '';
    const status=document.querySelector('[data-telemetry-status]');
    if(status)status.textContent=latestError;
  }
  function quoteCSV(value){
    let text=String(value??'');
    // Prevent formula injection when server names become CSV cells.
    if(/^[\s]*[=+\-@]/.test(text))text="'"+text;
    return '"'+text.replace(/"/g,'""')+'"';
  }
  function exportCSV(){
    const rows=[['chart','server / series','timestamp (UTC)','value','range','downsampling']];
    for(const canvas of canvases){
      const info=chartData.get(canvas);
      if(!info)continue;
      const chart=canvas.dataset.dnsChart;
      const opts=choices(canvas);
      for(const series of seriesFor(canvas))for(const point of series.points){
        if(point.value!==null && point.time>=info.from && point.time<=info.to)
          rows.push([chart,series.label,new Date(point.time).toISOString(),point.value,opts.range,opts.step]);
      }
    }
    if(rows.length===1){alert('No measured samples are available to export.');return;}
    const blob=new Blob(['\ufeff'+rows.map(row=>row.map(quoteCSV).join(',')).join('\r\n')],{type:'text/csv;charset=utf-8'});
    const url=URL.createObjectURL(blob);
    const link=document.createElement('a');link.href=url;link.download=`easydns-web-metrics-${new Date().toISOString().slice(0,10)}.csv`;
    document.body.append(link);link.click();link.remove();URL.revokeObjectURL(url);
  }
  for(const select of [globalRange,globalStep])select?.addEventListener('change',()=>{savePrefs();poll();});
  toolbar?.querySelector('[data-telemetry-refresh]')?.addEventListener('click',()=>location.reload());
  toolbar?.querySelector('[data-telemetry-export]')?.addEventListener('click',exportCSV);
  const slider=toolbar?.querySelector('[data-time-scrub]'),shown=toolbar?.querySelector('[data-time-output]');
  slider?.addEventListener('input',()=>{
    scrub=Number(slider.value)/Number(slider.max);
    const info=chartData.get(canvases[0]);
    shown.textContent=scrub>=1||!info?'latest':new Date(info.from+(info.to-info.from)*scrub).toLocaleString('en-GB',{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit'});
    canvases.forEach(canvas=>{updateLegend(canvas);render(canvas);});
  });
  const observer=typeof ResizeObserver==='function'?new ResizeObserver(entries=>entries.forEach(e=>render(e.target))):null;
  if(observer)canvases.forEach(c=>observer.observe(c));
  else addEventListener('resize',()=>canvases.forEach(render));
  const paintSwatches=()=>document.querySelectorAll('.fleet-swatch').forEach((el,i)=>{
    if(!modern)return;
    const c=NODE_COLORS[i%4],d=DASHES[Math.floor(i/4)%4],on=d[0],len=on+d[1];
    el.style.background=d.length?`repeating-linear-gradient(90deg,${c} 0 ${on}px,transparent ${on}px ${len}px)`:c;
  });
  paintSwatches();
  document.addEventListener('themechange',()=>{
    if(!modern)return;
    Object.assign(PALETTE,themed());NODE_COLORS.splice(0,4,...nodeColors());
    paintSwatches();canvases.forEach(canvas=>{updateLegend(canvas);render(canvas);});
  });
  poll();
  setInterval(()=>{if(!document.hidden)poll();},15000);
  document.addEventListener('visibilitychange',()=>{if(!document.hidden)poll();});
})();
