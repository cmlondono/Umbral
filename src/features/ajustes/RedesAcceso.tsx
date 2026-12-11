import { useState } from 'react';
import type { Derived } from '../../state/derive';
import { adapter, set, toast, useStore } from '../../state/store';
import { Badge, Icon, Panel, st } from '../../design/ui';
import { Codigo2FA, Falta2FA } from '../servidor/Codigo2FA';

const SAFE = ['127.0.0.0/8', '::1/128', 'lan', '100.64.0.0/10', 'fd7a:115c:a1e0::/48'];
const BROAD = ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16'];
const reNet = /^(lan|[0-9a-f:.]+\/\d{1,3})$/i;

export function RedesAcceso({ d }: { d: Derived }) {
  const { totp } = useStore();
  const p = d.s.panel;
  const saved = p.allowNets || [];
  const [list, setList] = useState<string[]>(saved);
  const [text, setText] = useState('');
  const [bad, setBad] = useState('');
  const [asking, setAsking] = useState(false);
  const dirty = JSON.stringify(list) !== JSON.stringify(saved);
  const broad = list.filter((n) => BROAD.includes(n));
  const label = (n: string) =>
    n === 'lan' ? 'Red del servidor' + (p.lan ? ' (' + p.lan + ')' : '')
      : n === '100.64.0.0/10' || n === 'fd7a:115c:a1e0::/48' ? 'Tailscale'
        : n === '127.0.0.0/8' || n === '::1/128' ? 'El propio servidor'
          : 'Red ' + n;
  const add = () => {
    const v = text.trim().toLowerCase();
    if (!reNet.test(v)) { setBad('Escribe una red como 192.168.1.0/24, o «lan» para la red del servidor.'); return; }
    if (!list.includes(v)) setList([...list, v]);
    setText(''); setBad('');
  };
  const save = async (code: string) => {
    const snap = await adapter().setAllowNets(list, code);
    set({ snap, lastOk: Date.now(), online: true });
    setList(snap.panel.allowNets);
    setAsking(false);
    toast({ tone: 'ok', title: 'Redes guardadas', body: 'Desde ahora solo estas redes pueden abrir el panel.' });
  };

  return (
    <Panel title="Redes con acceso al panel" hint="Desde cualquier otra dirección, el servidor rechaza la conexión">
      <div className="pb" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div>
          {list.map((n) => (
            <div className="setrow" key={n} style={{ padding: '8px 0' }}>
              <div className="grow"><span className="strong">{label(n)}</span>{n !== 'lan' && <span className="sub mono">{n}</span>}</div>
              {BROAD.includes(n) && <Badge s={st('warn', 'Muy amplia')} />}
              <button className="btn btn-sm btn-quiet" onClick={() => setList(list.filter((x) => x !== n))} disabled={!d.srvOn} aria-label={'Quitar ' + label(n)}><Icon name="close" />Quitar</button>
            </div>
          ))}
        </div>
        <div className="mem-row">
          <input className={'inp mono' + (bad ? ' bad' : '')} value={text} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') add(); }} placeholder="192.168.1.0/24" aria-label="Red que añadir" spellCheck={false} style={{ width: 'min(240px,100%)' }} />
          <button className="btn btn-sm" onClick={add} disabled={!text.trim() || !d.srvOn}><Icon name="plus" />Añadir red</button>
          {JSON.stringify(list) !== JSON.stringify(SAFE) && <button className="btn btn-sm btn-quiet" onClick={() => setList(SAFE)} disabled={!d.srvOn}>Solo la red del servidor y Tailscale</button>}
        </div>
        {bad && <p className="f-msg bad" style={{ margin: 0 }}>{bad}</p>}
        {broad.length > 0 && <p className="f-msg" style={{ margin: 0, color: 'var(--warn)' }}><Icon name="alert" style={{ width: 14, height: 14, verticalAlign: '-2px' }} /> {broad.join(', ')} incluye más que la red del servidor: los equipos de otras VLAN que caigan dentro (invitados, IoT…) pueden llegar a la pantalla de inicio de sesión.</p>}
        <p className="f-msg" style={{ margin: 0 }}>Los contenedores de Docker nunca pueden abrir el panel, aunque su red esté en la lista. El propio servidor siempre tiene acceso, y por él entra Tailscale con HTTPS.</p>
        {dirty && (totp
          ? asking
            ? <Codigo2FA submitLabel="Guardar redes" onSubmit={save} onCancel={() => setAsking(false)} />
            : <div className="mem-row"><button className="btn btn-primary btn-sm" onClick={() => setAsking(true)} disabled={!d.srvOn || !list.length}>Guardar redes</button><button className="btn btn-quiet btn-sm" onClick={() => { setList(saved); setAsking(false); }}>Descartar</button></div>
          : <Falta2FA what="Cambiar las redes con acceso" />)}
      </div>
    </Panel>
  );
}
