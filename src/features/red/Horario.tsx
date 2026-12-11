import { useState } from 'react';
import type { NetDevice, SchedWindow } from '../../data/types';
import type { Derived } from '../../state/derive';
import { adapter, confirmModal, run } from '../../state/store';
import { Icon } from '../../design/ui';

const DAYS: [number, string, string][] = [[1, 'L', 'lunes'], [2, 'M', 'martes'], [3, 'X', 'miércoles'], [4, 'J', 'jueves'], [5, 'V', 'viernes'], [6, 'S', 'sábado'], [0, 'D', 'domingo']];

export function schedText(ws: SchedWindow[]) {
  return ws.map((w) => w.start + '–' + w.stop + ' ' + DAYS.filter(([d]) => w.days.includes(d)).map(([, l]) => l).join(' ')).join('; ');
}

export function schedStatus(d: Derived, mac: string): { has: boolean; ok: boolean | null; text: string } {
  const rt = d.s.router;
  const saved = rt.schedules[mac] || [];
  const differ = rt.schedDiffer.includes(mac);
  if (!saved.length && !differ) return { has: false, ok: null, text: '' };
  if (!d.srvOn || !rt.connected || !rt.schedRead) return { has: true, ok: null, text: 'Sin comprobar en el router' };
  if (rt.schedApplied.includes(mac)) return { has: true, ok: true, text: 'Comprobado en el router' };
  return { has: true, ok: false, text: saved.length ? 'El router no lo tiene tal cual' : 'El router tiene un horario que Umbral no guardó' };
}

export function ScheduleEditor({ d, v }: { d: Derived; v: NetDevice }) {
  const rt = d.s.router;
  const saved = rt.schedules[v.mac] || [];
  const [ws, setWs] = useState<SchedWindow[]>(saved);
  const [busy, setBusy] = useState(false);
  const status = schedStatus(d, v.mac);
  const name = v.name || v.mac;
  const reason = !d.srvOn ? 'No disponible: el servidor no responde.' : !rt.connected ? 'No disponible: el router no responde.'
    : !rt.caps.block ? 'No disponible: el usuario del router es de solo lectura. Para poner horarios necesita permiso para cambiar el cortafuegos.' : '';
  const valid = ws.every((w) => /^\d\d:\d\d$/.test(w.start) && /^\d\d:\d\d$/.test(w.stop) && w.start !== w.stop && w.days.length > 0);
  const dirty = JSON.stringify(ws) !== JSON.stringify(saved);
  const canSave = !reason && !busy && valid && (dirty || status.ok === false);
  const upd = (i: number, w: Partial<SchedWindow>) => setWs(ws.map((x, j) => (j === i ? { ...x, ...w } : x)));
  const apply = async (next: SchedWindow[]) => {
    setBusy(true);
    await run('No se pudo guardar el horario', () => adapter().setSchedule(v.mac, next), next.length
      ? { title: 'Horario aplicado en el router', body: name + ': sin Internet ' + schedText(next) + '.' }
      : { title: 'Horario quitado', body: name + ' vuelve a tener Internet a todas horas.' });
    setBusy(false);
  };
  const save = () => {
    if (!ws.length) { void apply([]); return; }
    confirmModal({
      title: '¿Aplicar el horario a ' + name + '?',
      body: 'En estas franjas el router no le dará salida a Internet: ' + schedText(ws) + '. Seguirá conectado a la red de casa. Lo aplica el router con su propia hora' +
        (rt.info?.clock ? ' (eran las ' + rt.info.clock + ' en el router en la última lectura)' : '') + ', aunque Umbral esté apagado. Las conexiones ya abiertas pueden tardar unos minutos en cortarse.',
      confirmLabel: 'Aplicar horario',
      onConfirm: () => apply(ws),
    });
  };

  return (
    <div className="ag">
      <h3>Horario sin Internet</h3>
      <p>Franjas en las que el router no le da salida a Internet; sigue conectado a la red de casa. Si una franja termina antes de empezar, como de 22:00 a 07:00, acaba al día siguiente.
        {rt.connected && (rt.info?.clock ? ' El router aplica su propia hora: eran las ' + rt.info.clock + ' en la última lectura.' : ' El usuario del router no puede leer su hora; revisa que esté bien en el router.')}</p>
      {status.has && (
        <p className="small" role="status" style={{ display: 'flex', gap: 6, alignItems: 'center', margin: '0 0 10px', color: status.ok === false ? 'var(--warn)' : undefined }}>
          <Icon name={status.ok ? 'check' : status.ok === false ? 'alert' : 'help'} style={{ width: 14, height: 14, color: status.ok ? 'var(--ok)' : undefined }} />
          {status.text}{status.ok === false ? (saved.length ? '. Pulsa «Guardar horario» para dejarlo como se ve aquí.' : '. Pulsa «Guardar horario» para quitarlo.') : '.'}
        </p>
      )}
      {v.vendor === 'MAC privada (aleatoria)' && <p className="small muted" style={{ margin: '0 0 10px' }}>Este equipo usa una MAC privada: si la cambia, el horario deja de aplicarse.</p>}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
        {ws.map((w, i) => (
          <div key={i} style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
            <label className="small" style={{ display: 'flex', gap: 6, alignItems: 'center' }}>De
              <input className="inp" type="time" value={w.start} onChange={(e) => upd(i, { start: e.target.value })} aria-label={'Inicio de la franja ' + (i + 1)} style={{ width: 110 }} /></label>
            <label className="small" style={{ display: 'flex', gap: 6, alignItems: 'center' }}>a
              <input className="inp" type="time" value={w.stop} onChange={(e) => upd(i, { stop: e.target.value })} aria-label={'Fin de la franja ' + (i + 1)} style={{ width: 110 }} /></label>
            <span role="group" aria-label={'Días de la franja ' + (i + 1)} style={{ display: 'flex', gap: 4 }}>
              {DAYS.map(([dd, l, full]) => {
                const on = w.days.includes(dd);
                return <button key={dd} className={'btn btn-sm' + (on ? ' btn-primary' : '')} aria-pressed={on} title={full} aria-label={full}
                  onClick={() => upd(i, { days: on ? w.days.filter((x) => x !== dd) : [...w.days, dd].sort() })} style={{ minWidth: 32, padding: '0 8px' }}>{l}</button>;
              })}
            </span>
            <button className="btn btn-sm btn-quiet" onClick={() => setWs(ws.filter((_, j) => j !== i))} aria-label={'Quitar la franja ' + (i + 1)}><Icon name="close" />Quitar</button>
            {w.start === w.stop && <span className="small" style={{ color: 'var(--warn)' }}>El inicio y el fin no pueden ser iguales.</span>}
            {!w.days.length && <span className="small" style={{ color: 'var(--warn)' }}>Elige al menos un día.</span>}
          </div>
        ))}
      </div>
      <div className="ag-list" style={{ marginTop: 12 }}>
        {ws.length < 6 && <div className="ag-item"><button className="btn" onClick={() => setWs([...ws, { start: '22:00', stop: '07:00', days: [1, 2, 3, 4, 5] }])} disabled={!!reason}><Icon name="plus" />Añadir franja</button></div>}
        <div className="ag-item"><button className="btn btn-primary" onClick={save} disabled={!canSave}>{busy ? 'Guardando…' : 'Guardar horario'}</button></div>
        {saved.length > 0 && <div className="ag-item"><button className="btn btn-quiet btn-danger" onClick={() => { setWs([]); void apply([]); }} disabled={!!reason || busy}>Quitar horario</button></div>}
      </div>
      {reason && <p className="small muted" style={{ marginTop: 8 }}>{reason}</p>}
    </div>
  );
}
