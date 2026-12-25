'use strict';
let inSweep=false,lastCurve='';
const sweepSlots=['usb','h1'];
const sweepSize=(s,k)=>Object.keys(s.Sweep.Runs[k]).length;
const sweepCount=s=>sweepSize(s,'usb')+sweepSize(s,'h1');
const validPoint=v=>v?.Status==='ok';
const sweepTime=sec=>Math.floor(sec/60)+' min '+String(Math.floor(sec%60)).padStart(2,'0')+' s';

function wireSweep(){
  $('freqMode').onclick=()=>mode(false,true);
  $('freqReset').onclick=()=>{
    if(confirm('¿Borrar todos los bloques del barrido de cable y H1? Descargá el ZIP antes de borrar. Las otras pruebas se conservan.'))run('reset-sweep');
  };
  $('freqPeak').onchange=$('freqSide').onchange=()=>drawFrequency(current);
  $('retryBlock').onclick=()=>{
    const hz=$('freqRetry').value;
    if(selected&&hz&&confirm('¿Repetir '+hz+' Hz con '+(selected==='usb'?'cable':'H1')+'? Se reemplazará el bloque si termina correctamente.'))run('sweep/'+selected+'/'+hz);
  };
}

function paintSweep(s){
  const q=s.Sweep,r=q.Runs,busy=!!s.Busy,playing=s.Busy.startsWith('sweep/');
  const active=s.Busy.split('/')[1],repeat=playing&&!s.Busy.endsWith('/pending');
  const size=q.Order.length,usb=sweepSize(s,'usb'),h1=sweepSize(s,'h1'),done=usb===size&&h1===size;
  const ready=selected==='usb'||(selected==='h1'&&usb===size&&s.Found.Gain===1);
  const remaining=ready?size-sweepSize(s,selected):0;
  const target=usb<size?'usb':'h1';
  const fresh=q.Order.slice().sort((a,b)=>a-b);
  $('report').hidden=$('view').hidden=$('reset').hidden=$('handReset').hidden=true;
  $('scan').hidden=busy;
  $('scan').className=remaining?'secondary':'';
  $('start').hidden=busy||!remaining;
  $('start').textContent=(remaining===size?'Medir ':'Retomar ')+(selected==='usb'?'cable':'H1')+' · '+sweepTime(remaining*s.Total);
  $('stop').textContent='Detener · Esc';
  $('stop').hidden=$('meter').hidden=!playing;
  if(!busy&&(!ready||selected==='usb'&&usb===size&&!done))$('defaultBox').hidden=false;
  const warning=[s.Error,q.Warning].filter(Boolean).join(' ');
  $('alert').hidden=!warning;
  $('alert').textContent=warning;
  $('save').textContent='Cada bloque de 36 s se guarda en esta PC.';
  $('freqReset').hidden=busy||!(usb+h1||q.Warning);
  $('freqDownload').hidden=busy;
  $('freqDownload').textContent=done?'Descargar ZIP':'Descargar ZIP parcial';
  $('freqReport').hidden=usb+h1===0;
  for(const k of sweepSlots){
    $(k+'Count').textContent=sweepSize(s,k)+' / '+size+' guardados';
    const ticks=fresh.map(hz=>{
      const item=node('small',hz);
      item.classList.toggle('complete',!!r[k][hz]);
      item.classList.toggle('running',k===active&&hz===q.Current);
      item.title=hz+' Hz · '+(k===active&&hz===q.Current?'Midiendo':r[k][hz]?'Guardado':'Pendiente');
      return item;
    });
    $(k+'Ticks').replaceChildren(...ticks);
  }
  $('repeatTools').hidden=busy||!ready||!sweepSize(s,selected);
  if(!$('repeatTools').hidden){
    $('freqRetry').replaceChildren(...fresh.filter(hz=>r[selected][hz]).map(hz=>new Option(hz+' Hz · '+(selected==='usb'?'Cable':'H1'),String(hz))));
  }
  if(playing){
    const pos=Math.floor((s.Seconds-s.Lead)/s.Step);
    const t=q.Tones[pos%q.Tones.length];
    const i=repeat?0:sweepSize(s,active);
    const n=repeat?1:size;
    const elapsed=i*s.Total+Math.min(s.Seconds,s.Total);
    $('status').textContent=(active==='usb'?'CABLE':'H1')+' · '+(repeat?'REPETICIÓN':'BLOQUE '+Math.min(i+1,n)+' DE '+n);
    $('headline').textContent=q.Current+' Hz · Dejá el mando quieto';
    $('guide').textContent='No toques el mando ni cambies la conexión durante el barrido.';
    $('stage').textContent=pos<0?'Midiendo el reposo':pos>=q.Tones.length*3?'Guardando el bloque…':
      'Vuelta '+(1+Math.floor(pos/q.Tones.length))+' de 3 · '+describe({...t,Hz:q.Current});
    $('clock').textContent='Quedan ≈ '+sweepTime(n*s.Total-elapsed);
    const bar=document.querySelector('#meter progress');
    bar.max=n*s.Total;bar.value=elapsed;
    $('next').textContent='Si detenés la prueba, vas a poder retomar desde el primer bloque pendiente.';
  }else if(busy){
    $('status').textContent='DETECCIÓN';
    $('headline').textContent='Buscando el mando…';
    $('guide').textContent='Comprobando el audio de cuatro canales.';
    $('next').textContent='';
  }else{
    $('status').textContent=done?'BARRIDO COMPLETO':usb===size&&selected!=='h1'&&!h1?'CABLE GUARDADO':
      selected?'MANDO DETECTADO':usb+h1?'BARRIDO RECUPERADO':'RESPUESTA EN FRECUENCIA';
    $('headline').textContent=done?'Comparación lista':selected?s.Found.Model+' · '+names[slots.indexOf(selected)]:
      target==='usb'?'Conectá el DualSense por cable':'Conectá el dongle H1';
    $('guide').textContent=selected?audioName(s.Found,selected):'Cerrá Steam, juegos y el configurador. Activá el audio del mando y dejá un solo dispositivo conectado.';
    $('next').textContent=done?'Descargá el ZIP con las dos curvas y las muestras originales.':
      selected==='stable'?'Esta prueba requiere el firmware H1 (71546bd-h1). Conectá el dispositivo correspondiente y volvé a detectar.':
      selected==='h1'&&usb<size?'Primero completá los nueve bloques por cable.':
      selected==='h1'&&!ready?'Ajustá la ganancia del dongle a 1,0 y volvé a detectar.':
      remaining?'Verificá la salida de audio. Se medirán todos los bloques pendientes automáticamente.':
      usb===size?'Ya podés desconectar el cable de la PC. Dejalo flojo en el mando, enlazá H1 y volvé a detectar.':
      'Pulsá Detectar mando. La prueba de mesa de 36 s se guarda aparte.';
  }
  if(usb+h1){
    const key=JSON.stringify(r);
    if(lastCurve!==key){lastCurve=key;drawFrequency(s)}
  }
}
function drawFrequency(s){
  const q=s.Sweep;
  const index=q.Tones.findIndex(t=>t.Side===$('freqSide').value&&t.Peak===Number($('freqPeak').value));
  const hz=q.Order.slice().sort((a,b)=>a-b);
  const values=hz.map(f=>sweepSlots.map(k=>q.Runs[k][f]?.Values[index]));
  let pairs=0;
  for(const f of hz)q.Tones.forEach((_,i)=>{
    if(sweepSlots.every(k=>validPoint(q.Runs[k][f]?.Values[i])))pairs++;
  });
  $('freqSummary').textContent=pairs+' de 72 pares comparables en el barrido. Elegí el lado y la intensidad para ver su curva.';
  const rows=values.map(([a,b],i)=>{
    const tr=node('tr');
    tr.append(node('td',hz[i]+' Hz'));
    for(const v of [a,b]){
      const td=node('td',validPoint(v)?fmt(v.Amplitude):v?stateLabel[v.Status]:'—');
      if(v)td.title='Repeticiones '+v.Reps.map(fmt).join(' / ')+' · Umbral '+fmt(v.Limit);
      tr.append(td);
    }
    const pct=validPoint(a)&&validPoint(b)&&a.Amplitude>0?100*(b.Amplitude/a.Amplitude-1):null;
    tr.append(node('td',pct===null?'—':(pct>0?'+':'')+fmt(pct)+' %'));
    return tr;
  });
  $('freqRows').replaceChildren(...rows);
  const svg=$('curve');svg.replaceChildren();
  function add(tag,attrs,text){
    const el=document.createElementNS('http://www.w3.org/2000/svg',tag);
    for(const [k,v] of Object.entries(attrs))el.setAttribute(k,v);
    if(text!==undefined)el.textContent=text;
    svg.append(el);return el;
  }
  const peak=Math.max(1,...values.flat().filter(validPoint).map(v=>v.Amplitude));
  const unit=10**Math.floor(Math.log10(peak/4));
  const top=Math.ceil(peak/4/unit)*4*unit;
  const x=i=>65+i*88, y=v=>194-172*v/top;
  const caption={fill:'#43596a','font-size':14};
  for(let i=0;i<=4;i++){
    const a=i*top/4;
    add('line',{x1:65,y1:y(a),x2:769,y2:y(a),stroke:'#d6e0e7'});
    add('text',{...caption,x:56,y:y(a)+5,'text-anchor':'end'},fmt(a));
  }
  hz.forEach((f,i)=>add('text',{...caption,x:x(i),y:217,'text-anchor':'middle'},f+' Hz'));
  ['#2756b3','#007565'].forEach((color,k)=>{
    let prev=null;
    values.forEach((pair,i)=>{
      const v=pair[k];
      if(!validPoint(v)){prev=null;return}
      const cx=x(i),cy=y(v.Amplitude);
      if(prev)add('line',{x1:prev.cx,y1:prev.cy,x2:cx,y2:cy,stroke:color,'stroke-width':2.5,'stroke-dasharray':k?'6 4':'none'});
      if(k)add('path',{d:'M'+cx+' '+(cy-5)+'l5 5 -5 5 -5 -5Z',fill:color,stroke:'white'});
      else add('circle',{cx,cy,r:5,fill:color,stroke:'white'});
      prev={cx,cy};
    });
  });
}
