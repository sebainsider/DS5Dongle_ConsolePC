'use strict';
const $ = id => document.getElementById(id);
const slots = ['usb','stable','h1'];
const versions = ['USB','71546bd','71546bd-h1'];
const names = ['Cable','Estable','H1'];
const stateLabel = {ruido:'Bajo el umbral',variable:'Variable',incompleto:'Sin datos'};
const fmt = n => n.toLocaleString('es-AR',{maximumFractionDigits:2});
const describe = t => (t.Side==='L'?'Izq.':'Der.')+' · '+t.Hz+' Hz · pico '+t.Peak;
let pending=false,timer,selected,lastReport,unsaved=false,closed=false;
function node(tag,text,cls) {
  const n=document.createElement(tag);
  if(text!==undefined)n.textContent=text;
  if(cls)n.className=cls;
  return n;
}
function compare(values){
  if(!values[0]||!values[1]&&!values[2])return 'Falta el dongle';
  if(!values[1]||!values[2]){
    const u=values[0],d=values[1]||values[2];
    if(u.Status!=='ok'||d.Status!=='ok')return 'Sin evidencia';
    const margin=v=>Math.max(v.Limit,v.Range);
    if(Math.abs(d.Amplitude-u.Amplitude)<=margin(d)+margin(u))return 'Sin diferencia clara';
    return d.Amplitude>u.Amplitude?'Mayor amplitud':'Menor amplitud';
  }
  if(values.some(v=>v.Status!=='ok'))return 'Sin evidencia';
  const [u,a,b]=values;
  const err=Math.abs(u.Amplitude-a.Amplitude)-Math.abs(u.Amplitude-b.Amplitude);
  // The reference enters both absolute errors. Conservative heuristic,
  // not a statistical confidence interval and not a global fidelity score.
  const margin=v=>Math.max(v.Limit,v.Range);
  if(Math.abs(err)<=2*margin(u)+margin(a)+margin(b))return 'Sin diferencia clara';
  return err>0?'H1':'Estable';
}
function report(s){
  const data=s.Results;
  const key=JSON.stringify(data);
  $('report').hidden=Object.keys(data).length===0;
  $('view').hidden=$('report').hidden;
  $('reset').hidden=$('report').hidden||!!s.Busy;
  $('download').hidden=!!s.Busy;
  if(key===lastReport)return;
  lastReport=key;
  const summary=$('summary'), body=$('report').querySelector('tbody');
  summary.replaceChildren();body.replaceChildren();
  slots.forEach((k,i)=>{
    const r=data[k];
    if(!r)return;
    const [zeros,ones]=r.LPFCounts||[0,0];
    const bit=zeros&&ones?'mixto':zeros?'0':ones?'1':'sin registro';
    summary.append(node('span',names[i]+' · '+Math.round(r.Hz)+' muestras/s · bit LPF '+bit,k));
  });
  let count=0;
  const full=slots.every(k=>data[k]);
  const dual=data.usb&&(data.stable||data.h1);
  $('report').querySelector('thead th:last-child').textContent=full?'Más cerca del cable':'Frente al cable';
  s.Tones.forEach((t,i)=>{
    const row=node('tr');
    row.append(node('td',describe(t)));
    const vs=slots.map(k=>data[k]?.Values[i]);
    const scale=Math.max(1,...vs.map(v=>v?.Amplitude||0));
    vs.forEach((v,j)=>{
      const cell=node('td',undefined,slots[j]);
      if(!v)cell.textContent='—';
      else{
        cell.title='Repeticiones: '+v.Reps.map(fmt).join(' / ')+' · Umbral: '+fmt(v.Limit);
        if(v.Status!=='ok')cell.append(node('i',stateLabel[v.Status]));
        else{
          const bar=node('progress');bar.max=scale;bar.value=v.Amplitude;
          bar.setAttribute('aria-label',names[j]+' · '+describe(t));
          cell.append(node('b',fmt(v.Amplitude)));
          if(j>0&&vs[0]?.Status==='ok'){
            const delta=Math.round(1000*(v.Amplitude/vs[0].Amplitude-1))/10;
            cell.append(node('small','  '+(delta>0?'+':'')+fmt(delta)+' %'));
          }
          cell.append(bar);
        }
      }
      row.append(cell);
    });
    const decision=compare(vs);
    if(decision==='H1'||decision==='Estable')count++;
    row.append(node('td',decision,decision==='H1'?'h1':decision==='Estable'?'stable':''));
    body.append(row);
  });
  $('verdict').textContent=full?
    (count?'En '+count+' de '+s.Tones.length+' pruebas se pudo distinguir qué versión se acercó más al cable. Revisá especialmente los tonos más suaves.':'No hay evidencia suficiente para elegir una versión. Revisá los tonos bajo el umbral y la variación entre repeticiones.'):
    dual?'El porcentaje muestra cuánto cambia la amplitud frente al cable en cada tono. Podés descargar esta comparación o sumar el otro firmware.':
    'Medí una versión del dongle para ver la diferencia por tono.';
}
function paintDesk(s){
  const r=s.Results, d=s.Found;
  const slot=slots[versions.indexOf(d?.Version)];
  const next=slots.find(k=>!r[k]);
  const busy=!!s.Busy;

  $('quit').disabled=busy;
  $('save').textContent=s.Unsaved?'Sin guardar en disco. Descargá el ZIP.':
    r.usb?'Serie guardada en esta PC. Se recupera al volver a abrir.':'Guardado automático en esta PC';
  const measuring=busy&&s.Busy!=='scan';
  selected=slot;
  slots.forEach(k=>{
    $(k).classList.toggle('done',!!r[k]);
    $(k).classList.toggle('active',k===(measuring?s.Busy:slot||next));
    $(k).querySelector('span').textContent=k===s.Busy?'Midiendo':r[k]?'Listo':'';
  });
  $('scan').hidden=busy;
  $('scan').className=slot&&!r[slot]?'secondary':'';
  $('stop').hidden=!measuring;
  $('meter').hidden=!measuring;
  $('start').hidden=busy||!slot||(!r.usb&&slot!=='usb')||(slot!=='usb'&&d.Gain!==1);
  $('alert').hidden=!s.Error;
  $('alert').textContent=s.Error;
  $('next').textContent='';
  if(busy){
    $('status').textContent=measuring?'CAPTURA EN CURSO':'DETECCIÓN';
    $('headline').textContent=measuring?'Dejá el mando quieto':'Buscando el mando y su salida de audio…';
    $('guide').textContent=measuring?'No pulses botones ni desconectes el dispositivo.':'Comprobando la conexión USB y los cuatro canales del DualSense.';
    const pos=Math.floor((s.Seconds-s.Lead)/s.Step);
    const t=s.Tones[pos%s.Tones.length];
    const stage=pos<0?'Reposo inicial':pos>=s.Tones.length*3?'Finalizando':('Vuelta '+(1+Math.floor(pos/s.Tones.length))+' de 3 · '+describe(t));
    $('stage').textContent=stage;
    $('clock').textContent=Math.min(Math.floor(s.Seconds),s.Total)+' / '+s.Total+' s';
    document.querySelector('#meter progress').value=s.Seconds;
  }else{
    const justSaved=slot && s.Last===slot && !s.Unsaved;
    $('status').textContent=s.Last==='restore'?'SERIE RECUPERADA':slot?(s.Last===slot?(s.Unsaved?'SOLO EN MEMORIA':'GUARDADA EN DISCO'):'MANDO DETECTADO'):'PREPARACIÓN';
    $('headline').textContent=slot?d.Model+' · '+names[slots.indexOf(slot)]:(!next?'Serie terminada':next==='usb'?'Conectá el mando por USB':'Conectá el dongle con el mando enlazado');
    $('guide').textContent=slot?audioName(d,slot):
      'Cerrá Steam, juegos y emuladores. Dejá conectado un solo mando. Activá el audio del DualSense y desenchufá los auriculares.';
    $('start').textContent=r[slot]?'Repetir 36 s':'Medir 36 s';
    if(slot&&slot!=='usb'&&!r.usb)$('next').textContent='Para empezar necesitamos la referencia. Desenchufá el dongle, conectá el cable directamente al mando y pulsá Detectar mando.';
    else if(slot&&slot!=='usb'&&d.Gain!==1)$('next').textContent='Configurá la ganancia háptica en 1,0 desde la web. Guardá y volvé a detectar.';
    else if(s.Unsaved)$('next').textContent='Descargá las mediciones antes de seguir.';
    else if(!next)$('next').textContent='Serie completa. Descargá el ZIP para compartir los resultados.';
    else if(slot&&!r[slot])$('next').textContent='Verificá que la salida indicada sea la del mando. Cuando esté apoyado, pulsá Medir 36 s.';
    else if(r.usb&&(r.stable||r.h1))$('next').textContent='Ya podés descargar la comparación. Para agregar el otro firmware, instalalo en el dongle y volvé a detectar.';
    else if(r.usb)$('next').textContent='Enlazá el mando con el dongle y pulsá Detectar mando cuando Windows lo reconozca.';
    if(justSaved)$('next').textContent='Ya podés desconectar. '+$('next').textContent;
  }
  report(s);
}
let activeMode='continuidad',current=null,stopQueued=false;
const modeButtons={continuidad:'continuityMode',mesa:'deskMode',mano:'handMode',frecuencia:'freqMode'};
const scoreLabel=v=>v+' / 5';
function createBlocks(patterns){
  patterns.forEach(p=>{
    const row=node('div',undefined,'block');
    row.id='block-'+p.ID;
    const label=node('div',undefined,'pattern');
    label.append(node('b',p.Name),node('small',p.Hz+' Hz'),node('span',p.Hint));
    const play=node('button','Probar · 6 s','secondary');
    play.onclick=()=>{
      if(current.Busy){if(play.classList.contains('stopHere'))stopTest();return}
      if(selected)run('feel/'+selected+'/'+p.ID);
    };
    row.append(label,play);
    slots.forEach((slot,i)=>{
      const field=node('label',undefined,'score '+slot);
      const select=node('select');
      select.setAttribute('aria-label',p.Name+' · '+names[i]);
      select.add(new Option('—',''));
      for(let score=0;score<=5;score++)select.add(new Option(scoreLabel(score),String(score)));
      select.onchange=()=>run('rate/'+slot+'/'+p.ID+'/'+(select.value||'clear'));
      field.append(node('span',names[i]),select);
      row.append(field);
    });
    $('blocks').append(row);
  });
}
function audioName(d,slot){
  return (d.Audio||'DualSense')+' · 4 canales · 48 kHz'+(slot==='usb'?'':(' · '+d.Version+' · ganancia '+fmt(d.Gain)+' · '+['250 Hz','500 Hz','1000 Hz','Real Time'][d.Poll]+' · búfer '+d.Buffer+' · '+(d.Packet?'simple':'doble')));
}
function paintHand(s){
  const d=s.Found, runs=s.Hand.Runs, busy=!!s.Busy, playing=s.Busy.startsWith('feel/');
  const [,active,block]=s.Busy.split('/');
  const hasRuns=Object.keys(runs).length>0;
  const ready=selected&&(selected==='usb'||d.Gain===1);
  const finished=s.Last.startsWith('feel/');
  const list=block==='all'?s.Patterns:s.Patterns.filter(p=>p.ID===block);
  const length=s.HoldLead+s.HoldStep*list.length;
  const pos=Math.floor((s.Seconds-s.HoldLead)/s.HoldStep);
  const now=list[pos];
  $('report').hidden=$('view').hidden=$('reset').hidden=true;
  $('scan').hidden=busy;
  $('scan').className=ready?'secondary':'';
  $('start').hidden=busy||!ready;
  $('start').textContent='Probar todo · '+(s.HoldLead+s.HoldStep*s.Patterns.length)+' s';
  $('stop').hidden=$('meter').hidden=!playing;
  $('stop').textContent='Detener · Esc';
  $('handReset').hidden=$('handDownload').hidden=busy||!hasRuns;
  $('save').textContent=s.Hand.Unsaved?'Sin guardar en disco. Descargá el CSV.':hasRuns?'Prueba subjetiva guardada en esta PC.':'Las puntuaciones se guardan aparte en esta PC.';
  const msg=[s.Error,s.Hand.Warning].filter(Boolean).join(' ');
  $('alert').hidden=!msg;
  $('alert').textContent=msg;
  $('next').textContent='';
  if(playing){
    $('status').textContent='PRUEBA EN MANO · '+names[slots.indexOf(active)].toUpperCase();
    $('headline').textContent=pos<0?'Agarrá el mando con las dos manos':now?now.Name+' · '+now.Hz+' Hz':'Finalizando…';
    $('guide').textContent=pos<0?'El primer pulso empieza en '+Math.ceil(s.HoldLead-s.Seconds)+' s.':now?.Hint||'Esperá a que termine la reproducción.';
    $('stage').textContent=pos<0?'Preparación':now?'Bloque '+(pos+1)+' de '+list.length:'Fin';
    $('clock').textContent=Math.min(Math.floor(s.Seconds),length)+' / '+length+' s';
    const bar=document.querySelector('#meter progress');
    bar.max=length;bar.value=s.Seconds;
    $('next').textContent='Si te resulta incómodo, soltá el mando y pulsá Esc con esta pestaña activa.';
  }else if(busy){
    $('status').textContent='DETECCIÓN';
    $('headline').textContent='Buscando el mando y su salida de audio…';
    $('guide').textContent='Esperá a que Windows reconozca la conexión.';
  }else{
    $('status').textContent=finished?'REPRODUCCIÓN TERMINADA':selected?'MANDO DETECTADO':'PRUEBA SUBJETIVA';
    $('headline').textContent=selected?d.Model+' · '+names[slots.indexOf(selected)]:'Conectá el cable o el dongle';
    $('guide').textContent=selected?audioName(d,selected):'Cerrá Steam y los juegos. Dejá un solo mando conectado y activá su salida de audio.';
    $('next').textContent=!selected?'Pulsá Detectar mando. Podés empezar con cualquiera de las conexiones.':
      !ready?'Configurá la ganancia del dongle en 1,0 y volvé a detectar.':
      finished?'Ya podés puntuar o repetir un bloque. Si cambiás la conexión, volvé a pulsar Detectar mando.':
      'Probá todo o elegí un bloque abajo. Los pulsos suben hasta una intensidad fuerte. Podés detenerlos con Esc.';
  }
  let played=0,rated=0;
  s.Patterns.forEach((p,i)=>{
    const row=$('block-'+p.ID),btn=row.querySelector('button');
    row.classList.toggle('playing',playing&&now?.ID===p.ID);
    const stopHere=playing&&(block===p.ID||block==='all'&&now?.ID===p.ID);
    btn.disabled=!stopHere&&(busy||!ready);
    btn.className=stopHere?'stopHere':'secondary';
    btn.textContent=stopHere?'Detener':'Probar · '+(s.HoldLead+s.HoldStep)+' s';
    btn.setAttribute('aria-label',stopHere?'Detener la prueba':'Probar '+p.Name);
    slots.forEach(k=>{
      const select=row.querySelector('.'+k+' select');
      const r=runs[k],canRate=r?.Played[i],n=r?.Scores[i];
      select.disabled=busy||!canRate;
      select.options[0].text=canRate?'Puntuar':'—';
      select.value=n==null?'':String(n);
      select.classList.toggle('done',n!=null);
      if(canRate)played++;
      if(n!=null)rated++;
    });
  });
  $('rated').textContent=played?rated+' de '+played+' bloques probados con puntuación. Podés corregirla o dejarla pendiente.':'Las casillas se habilitan cuando termina la reproducción. La prueba en mano no modifica las mediciones de la mesa.';
}
function paint(s){
  if(!current){
    createBlocks(s.Patterns);
    const hash=location.hash.slice(1);
    if(Object.hasOwn(modeButtons,hash))activeMode=hash;
    else if(hash==='report')activeMode='mesa';
  }
  current=s;
  if(s.Busy&&s.Busy!=='scan'){
    const action=s.Busy.split('/')[0];
    activeMode=action==='feel'?'mano':action==='sweep'?'frecuencia':action==='continuity'?'continuidad':'mesa';
  }
  selected=slots[versions.indexOf(s.Found?.Version)];
  unsaved=s.Unsaved||s.Hand.Unsaved||s.Continuity.Unsaved;
  $('quit').disabled=!!s.Busy;
  for(const [mode,id] of Object.entries(modeButtons)){
    $(id).disabled=!!s.Busy;
    $(id).setAttribute('aria-pressed',String(mode===activeMode));
  }
  const continuous=activeMode==='continuidad',sweep=activeMode==='frecuencia';
  const hand=activeMode==='mano',desk=activeMode==='mesa';
  $('continuityIntro').hidden=$('continuityInstructions').hidden=!continuous;
  $('freqIntro').hidden=$('freqInstructions').hidden=!sweep;
  $('handIntro').hidden=$('handPanel').hidden=$('handInstructions').hidden=!hand;
  $('deskIntro').hidden=$('steps').hidden=$('instructions').hidden=!desk;
  if(!continuous)$('continuityReport').hidden=$('continuityReset').hidden=true;
  if(!sweep)$('freqReport').hidden=$('freqReset').hidden=true;
  if(!hand)$('handReset').hidden=true;
  if(!desk)$('report').hidden=$('view').hidden=$('reset').hidden=true;
  $('defaultBox').hidden=!!s.Busy||!!s.Found;
  const choices=s.AudioChoices||[];
  $('chooseAudio').hidden=!choices.length;
  $('outputs').replaceChildren(new Option('Elegí una salida…',''));
  choices.forEach((c,i)=>$('outputs').add(new Option(c.Name+' · '+(i+1),String(i))));
  $('useOutput').disabled=true;
  if(continuous)paintContinuity(s);
  else if(sweep)paintSweep(s);
  else if(hand)paintHand(s);
  else{
    $('stop').textContent='Cancelar';
    document.querySelector('#meter progress').max=s.Total;
    paintDesk(s);
  }
  const redirect=!continuous&&!s.Busy&&s.Found&&s.Continuity.Slot;
  $('switchContinuity').hidden=!redirect;
  if(redirect){
    $('scan').className='secondary';
    $('defaultBox').hidden=true;
    $('status').textContent='DONGLE DETECTADO';
    $('headline').textContent=s.Found.Model+' · '+s.Found.Version;
    $('guide').textContent='Este firmware se mide en Continuidad. Las pruebas de cable, estable y H1 se conservan por separado.';
    $('next').textContent='';
  }
}
function mode(next){
  if(!Object.hasOwn(modeButtons,next)||!current||current.Busy||closed||pending)return;
  activeMode=next;
  history.replaceState(null,'','#'+next);
  paint(current);
}
function stopTest(){
  if(pending){stopQueued=true;return}
  run('stop');
}
wireSweep();
wireContinuity();
window.addEventListener('hashchange',()=>mode(location.hash.slice(1)));
for(const [name,id] of Object.entries(modeButtons))$(id).onclick=()=>mode(name);
$('handReset').onclick=()=>{
  if(confirm('¿Borrar solo las pruebas en mano y sus puntuaciones? Se conservan las mediciones de la mesa.'))run('reset-hand');
};
document.addEventListener('keydown',e=>{
  if(e.key==='Escape'&&activeMode!=='mesa'&&current?.Busy&&current.Busy!=='scan')stopTest();
});

function warn(msg){$('alert').textContent=msg;$('alert').hidden=false}
async function run(action){
  if(pending||closed)return;
  pending=true;clearTimeout(timer);
  let poll=false;
  try{
    if(action){
      if(action.startsWith('rate/')){
        $('blocks').querySelectorAll('select').forEach(el=>el.disabled=true);
        $('rated').textContent='Guardando puntuación…';
      }
      const res=await fetch(action,{method:'POST',headers:{'X-DS5-Lab':'1'}});
      if(!res.ok){const msg=await res.text();if(current)paint(current);warn(msg);return}
      if(action==='quit'){
        closed=true;
        const msg=node('section');
        msg.append(node('h2','Aplicación cerrada'),node('p',unsaved?'Podés cerrar esta pestaña.':'Podés cerrar esta pestaña. Al ejecutar el programa de nuevo se recuperará la última serie guardada.'));
        document.querySelector('main').replaceChildren(msg);
        return;
      }
    }
    const res=await fetch('state',{cache:'no-store'});
    if(!res.ok)throw Error('Offline');
    const s=await res.json();
    paint(s);poll=!!s.Busy;
  }catch(e){if(current)paint(current);warn('No se pudo leer la sesión local. Abrí de nuevo DS5-Haptics-Lab-1.7.exe y usá la pestaña nueva para recuperar lo guardado.')}
  finally{
    pending=false;
    const stop=stopQueued;stopQueued=false;
    if(stop&&poll)run('stop');
    else if(poll)timer=setTimeout(()=>run(),activeMode==='mano'?125:350);
  }
}
$('quit').onclick=()=>{
  if(!unsaved||confirm('Hay datos sin guardar. Descargá los datos del modo correspondiente antes de salir. ¿Cerrar de todos modos?'))run('quit');
};
setInterval(()=>{
  if(!closed&&!document.hidden)fetch('ping',{cache:'no-store'}).catch(()=>warn('Se interrumpió la sesión. Volvé a abrir DS5-Haptics-Lab-1.7.exe.'));
},60000);
$('defaultAudio').onclick=()=>run('scan-default');
$('outputs').onchange=()=>{$('useOutput').disabled=$('outputs').value===''};
$('useOutput').onclick=()=>{if($('outputs').value!=='')run('scan/'+$('outputs').value)};
$('scan').onclick=()=>run('scan');
$('start').onclick=()=>{
  if(activeMode==='continuidad')startContinuity();
  else if(selected)run(activeMode==='frecuencia'?'sweep/'+selected+'/pending':activeMode==='mano'?'feel/'+selected+'/all':selected);
};
$('stop').onclick=stopTest;
$('reset').onclick=()=>{if(confirm('¿Borrar solo las mediciones de la mesa y su copia local? Descargá el ZIP primero si querés conservarlas.'))run('reset')};
run();
