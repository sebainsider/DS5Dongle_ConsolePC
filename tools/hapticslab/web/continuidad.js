'use strict';

const continuityNames={base:'Base',h2:'H2'};
const continuitySlots=Object.keys(continuityNames);
let lastContinuity='';

function continuitySettings(d,slot){
  const output=['automático','integrado','auriculares','desactivado'][d.Speaker];
  const mic=['automático','integrado','auriculares','desactivado'][d.Mic];
  const lock=['desactivado','juego','sistema'][d.LockVolume];
  return audioName(d,slot)+' · altavoz '+output+' · ganancia del altavoz '+(d.SpeakerGain||'auto')+
    (mic?' · micrófono '+mic:'')+(lock?' · bloqueo de volumen '+lock:'');
}

function wireContinuity(){
  $('switchContinuity').onclick=()=>mode('continuidad');
  $('continuityReset').onclick=()=>{
    if(confirm('¿Borrar las mediciones de Base y H2 de esta PC? Descargá el ZIP primero para conservarlas. Las otras pruebas se mantienen.'))run('reset-continuity');
  };
}

function startContinuity(){
  if(!current||pending||current.Busy)return;
  const {Slot,Blocked,Runs}=current.Continuity;
  if(!Slot||Blocked)return;
  if(Runs[Slot]&&!confirm('¿Volver a medir '+continuityNames[Slot]+'? Una medición válida reemplazará la anterior de esa versión.'))return;
  run('continuity/'+Slot);
}

function continuityProgress(s){
  const {Duration,Onsets}=s.Continuity;
  const elapsed=Math.min(s.Seconds,Duration);
  const active=s.Busy.split('/')[1];
  $('status').textContent='MIDIENDO · '+continuityNames[active].toUpperCase();
  $('headline').textContent='Dejá el mando quieto';
  $('guide').textContent='Después de 2 s de reposo, el lado izquierdo vibra a 70 Hz. Escuchá los 8 pitidos suaves por el altavoz del mando.';
  const count=Onsets.filter(t=>t<=elapsed).length;
  $('stage').textContent=elapsed<2?'Reposo inicial':elapsed>=Duration?'Procesando…':
    '70 Hz · '+count+' de '+Onsets.length+' pitidos programados';
  $('clock').textContent=Math.floor(elapsed)+' / '+Duration+' s';
  const bar=document.querySelector('#meter progress');
  bar.max=Duration;
  bar.value=elapsed;
  $('next').textContent='Si no escuchás los pitidos, no uses el resultado. Revisá la salida y repetí la medición.';
}

function paintContinuity(s){
  const q=s.Continuity,r=q.Runs,d=s.Found,slot=q.Slot;
  const busy=!!s.Busy,playing=s.Busy.startsWith('continuity/');
  const count=continuitySlots.filter(k=>r[k]).length;
  const missing=continuitySlots.find(k=>!r[k]);
  const ready=d&&slot&&!q.Blocked;
  const warnings=[s.Error,q.Note,q.Blocked].filter(Boolean);
  if(q.Unsaved)warnings.push('Continuidad solo está en memoria. Descargá el ZIP antes de salir.');
  $('alert').textContent=[...new Set(warnings)].join(' ');
  $('alert').hidden=!warnings.length;
  $('scan').hidden=busy;
  $('scan').className=ready?'secondary':'';
  $('start').hidden=busy||!ready;
  $('start').textContent=(r[slot]?'Repetir ':'Medir ')+(continuityNames[slot]||'')+' · '+q.Duration+' s';
  $('stop').hidden=$('meter').hidden=!playing;
  $('stop').textContent='Detener · Esc';
  $('continuityReset').hidden=busy||!(count||q.Note);
  $('continuityDownload').hidden=busy;
  $('continuityDownload').textContent=count===2?'Descargar ZIP':'Descargar ZIP parcial';
  $('continuityReport').hidden=!count;
  $('save').textContent=q.Unsaved?'Sin guardar en disco. Descargá el ZIP.':count?
    'Continuidad guardada en esta PC.':'Guardado automático en esta PC';
  if(!s.Error)$('defaultBox').hidden=true;
  for(const k of continuitySlots){
    const card=$(k+'Card');
    const measuring=s.Busy==='continuity/'+k;
    card.classList.toggle('done',!!r[k]);
    card.classList.toggle('active',measuring||(!busy&&k===slot));
    card.querySelector('span').textContent=measuring?'Midiendo':r[k]?r[k].Valid+' / 8 pares válidos':
      !busy&&slot===k?'Detectado':'Pendiente';
  }
  const key=JSON.stringify(r);
  if(lastContinuity!==key){
    lastContinuity=key;
    if(count)drawContinuity(r,count);
  }
  if(playing)return continuityProgress(s);
  if(busy){
    $('status').textContent='DETECCIÓN';
    $('headline').textContent='Buscando el mando y su salida de audio…';
    $('guide').textContent='Comprobando el firmware y la salida de cuatro canales.';
    $('next').textContent='';
    return;
  }
  const complete=s.Last.startsWith('continuity/')&&r[s.Last.split('/')[1]];
  $('status').textContent=complete?(q.Unsaved?'SOLO EN MEMORIA':'GUARDADA EN DISCO'):
    d?'MANDO DETECTADO':count?'MEDICIONES DISPONIBLES':'PREPARACIÓN';
  $('headline').textContent=d?d.Model+' · '+(continuityNames[slot]||d.Version):
    count===2?'Ya tenés las dos mediciones':count?'Enlazá el mando con '+continuityNames[missing]:'Conectá el dongle y enlazá el mando';
  $('guide').textContent=d?(slot?continuitySettings(d,slot):
    'Para medir con el cable o una versión anterior, elegí otra prueba en la barra superior.'):
    'Cerrá Steam y los juegos. Dejá el mismo mando sobre una mesa firme, sin cable ni auriculares. No lo muevas entre pruebas.';
  $('next').textContent=q.Unsaved?'Descargá el ZIP ahora para conservar las mediciones.':
    d&&!ready?'Revisá la conexión y los ajustes. Después pulsá Detectar mando.':
    ready&&!r[slot]?'Apoyá el mando en la misma posición. Escuchá si salen los 8 pitidos suaves por el altavoz del DualSense.':
    count===2?'Descargá el ZIP con ambas mediciones y las muestras originales.':
    count?'Para completar la comparación, instalá '+continuityNames[missing]+' en el mismo dongle y volvé a detectar.':
    'Usá paquete doble, altavoz en Auto o integrado y ganancia háptica 1,0. Conservá el resto de los ajustes.';
}

function drawContinuity(r,count){
  const percent=n=>fmt(n)+' %',degrees=n=>fmt(n)+'°';
  const pp=n=>(n>0?'+':'')+fmt(n)+' pp';
  $('continuitySummary').textContent=(count===1?'Podés descargar esta medición o sumar la otra versión. ':'')+
    'Medianas de los pares válidos (mínimo 6 de 8). Esta prueba no mide latencia ni cuenta bloques perdidos. Si no oíste los 8 pitidos, repetí la medición.';
  const body=$('continuityRows'),details=$('continuityEvents');
  body.replaceChildren();
  details.replaceChildren();
  for(const [label,field,format] of [
    ['Caída con pitido','Drop',percent],['Caída sin sonido','ControlDrop',percent],
    ['Diferencia en puntos porcentuales','Excess',pp],
    ['Variación de fase con pitido','Phase',degrees],['Variación de fase sin sonido','ControlPhase',degrees],
  ]){
    const row=node('tr');
    const title=node('th',label);
    title.scope='row';
    row.append(title);
    for(const k of continuitySlots){
      const measurement=r[k];
      row.append(node('td',measurement?.Valid>=6?format(measurement[field]):'—'));
    }
    body.append(row);
  }
  for(const k of continuitySlots){
    const measurement=r[k];
    if(!measurement)continue;
    const d=measurement.Device;
    const group=node('div');
    const when=new Date(measurement.At).toLocaleString('es-AR',{dateStyle:'short',timeStyle:'short'});
    group.append(node('h3',continuityNames[k]+' · '+when),
      node('p',continuitySettings(d,k)),
      node('p',fmt(measurement.Hz)+' muestras/s · '+fmt(measurement.Repeated)+' lecturas repetidas'));
    const table=node('table'),head=node('tr');
    table.setAttribute('aria-label','Pares de '+continuityNames[k]);
    for(const label of ['Pitido','Con sonido','Sin sonido']){
      const th=node('th',label);
      th.scope='col';
      head.append(th);
    }
    table.createTHead().append(head);
    const events=table.createTBody();
    for(const e of measurement.Events){
      const row=events.insertRow();
      row.append(node('td',fmt(e.At)+' s'));
      if(e.Valid){
        row.append(node('td',percent(e.Drop)+' · '+degrees(e.Phase)),
          node('td',percent(e.ControlDrop)+' · '+degrees(e.ControlPhase)));
      }else{
        const reason=node('td',e.Reason||'Par descartado','discarded');
        reason.colSpan=2;
        row.append(reason);
      }
    }
    group.append(table);
    details.append(group);
  }
}
