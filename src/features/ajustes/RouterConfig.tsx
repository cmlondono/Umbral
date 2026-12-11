import { useEffect, useState } from 'react';
import type { RouterCaps, RouterConfig, RouterDetect, RouterTest } from '../../data/types';
import type { Derived } from '../../state/derive';
import { accept, adapter, confirmModal, toast } from '../../state/store';
import { Badge, Icon, Panel, Seg, dur, st } from '../../design/ui';

const RouterKindName: Record<string, string> = { openwrt: 'OpenWrt', mikrotik: 'MikroTik' };

const GUIDE: Record<'openwrt' | 'mikrotik', { url: string; user: string; steps: string[] }> = {
  openwrt: {
    url: 'https://192.168.1.1', user: 'root',
    steps: [
      'Funciona con OpenWrt 21 o posterior con LuCI, que viene de serie.',
      'Para ver los equipos y quién está por Wi-Fi basta un usuario de solo lectura (abajo, cómo crearlo). Con root, además, podrás quitar Internet a un equipo y reiniciar el router.',
      'Si la conexión falla con «no tiene luci-rpc», instala el paquete luci-mod-rpc en el router (Sistema › Software).',
      'Si LuCI usa un certificado propio, marca «Aceptar el certificado del router».',
    ],
  },
  mikrotik: {
    url: 'https://192.168.88.1', user: 'umbral',
    steps: [
      'Necesita RouterOS 7.1 o posterior, que trae la API REST.',
      'Activa el servicio www-ssl en IP › Services (o www, si prefieres http en tu red).',
      'Crea un usuario propio para Umbral en System › Users. Con un grupo con read y rest-api verás los equipos y quién está por Wi-Fi; añade write para quitar Internet a un equipo y reboot para reiniciar el router.',
      'Si el router usa su certificado autofirmado, marca «Aceptar el certificado del router».',
    ],
  },
};

/* Usuario de solo lectura en OpenWrt: un grupo de permisos (ACL) con lo que
 * Umbral lee y un usuario de rpcd con su propia contraseña. */
const OPENWRT_READONLY = `cat > /usr/share/rpcd/acl.d/umbral.json <<'EOF'
{
  "umbral": {
    "description": "Umbral: ver los equipos de la red",
    "read": {
      "ubus": {
        "system": ["board", "info"],
        "luci-rpc": ["getDHCPLeases", "getHostHints"],
        "iwinfo": ["devices", "info", "assoclist"],
        "uci": ["get"]
      },
      "uci": ["firewall"]
    }
  }
}
EOF
uci add rpcd login
uci set rpcd.@login[-1].username='umbral'
uci set rpcd.@login[-1].password="$(uhttpd -m 'LA-CONTRASEÑA')"
uci add_list rpcd.@login[-1].read='umbral'
uci commit rpcd
/etc/init.d/rpcd restart`;

/** «quitar Internet a un equipo y reiniciar el router», o vacío. */
function capsText(c: RouterCaps, yes: boolean) {
  return [c.block === yes && 'quitar Internet a un equipo', c.reboot === yes && 'reiniciar el router'].filter(Boolean).join(yes ? ' y ' : ' ni ');
}

function testText(t: RouterTest) {
  const what = (t.model || 'el router') + (t.firmware ? ' · ' + t.firmware : '');
  const sees = [t.leases >= 0 && t.leases + ' equipos que conoce', t.wifi >= 0 && t.wifi + ' conectados por Wi-Fi'].filter(Boolean).join(' y ');
  const can = capsText(t.caps, true), cannot = capsText(t.caps, false);
  return 'Conectado con ' + what + '.' + (sees ? ' Ve ' + sees + '.' : '') + (can ? ' Podrás ' + can + '.' : '') +
    (cannot ? ' Con este usuario no podrás ' + cannot + '.' : '') + (t.wifi < 0 ? ' Este usuario no puede leer los clientes Wi-Fi.' : '') + ' Ya puedes guardar.';
}

/* Integración con el router: solo los que tienen API (OpenWrt y MikroTik).
 * Si no hay ninguna, se busca en la puerta de enlace para proponerla.
 * La contraseña se guarda en el servidor y nunca vuelve al navegador. */
export function RouterSettings({ d }: { d: Derived }) {
  const saved = d.s.config.router;
  const rs = d.s.router;
  const [f, setF] = useState<RouterConfig>(saved.kind ? saved : { kind: '', url: '', user: '', insecure: false });
  const [pass, setPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [found, setFound] = useState<RouterDetect | null>(null);
  const blocked = d.serverBlocked;
  useEffect(() => {
    if (saved.kind || !d.srvOn) return;
    let live = true;
    adapter().detectRouter().then((r) => { if (live) setFound(r); }, () => {});
    return () => { live = false; };
  }, [saved.kind, d.srvOn]);
  const kind = f.kind || '';
  const g = kind ? GUIDE[kind] : null;
  const dirty = JSON.stringify(f) !== JSON.stringify(saved) || !!pass;
  const complete = !!kind && /^https?:\/\/\S+/.test(f.url) && !!f.user.trim() && (!!pass || rs.hasPassword);

  const pick = (k: RouterConfig['kind']) => {
    setMsg(null);
    if (!k) { setF({ kind: '', url: '', user: '', insecure: false }); return; }
    setF({ kind: k, url: f.url || GUIDE[k].url, user: f.kind === k ? f.user : GUIDE[k].user, insecure: f.insecure });
  };
  const test = async () => {
    setBusy(true); setMsg(null);
    try { setMsg({ ok: true, text: testText(await adapter().testRouter(f, pass || undefined)) }); }
    catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }); }
    setBusy(false);
  };
  const save = async () => {
    setBusy(true); setMsg(null);
    try {
      accept(await adapter().saveRouter(f, pass || undefined));
      setPass('');
      toast({ tone: 'ok', title: 'Router guardado', body: 'En Red verás los nombres que conoce el router y quién está conectado por Wi-Fi.' });
    } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }); }
    setBusy(false);
  };
  const remove = () => confirmModal({
    title: '¿Quitar la integración con el router?', body: 'Umbral dejará de leerlo y olvidará su contraseña. Los equipos que tengas bloqueados seguirán bloqueados en el router hasta que los desbloquees desde él.',
    confirmLabel: 'Quitar integración', confirmCls: 'btn btn-danger-solid',
    onConfirm: async () => { try { accept(await adapter().saveRouter({ kind: '', url: '', user: '', insecure: false })); setF({ kind: '', url: '', user: '', insecure: false }); toast({ tone: 'ok', title: 'Integración quitada', body: 'La contraseña del router se ha borrado del servidor.' }); } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) }); } },
  });

  const status = !rs.configured ? st('notConfigured', 'Sin integración') : rs.connected ? st('connected') : st('err', 'Sin respuesta');
  const readOnly = rs.connected && !rs.caps.block && !rs.caps.reboot;

  return (
    <Panel title="Router" id="router-h" hint="Solo routers con API: OpenWrt y MikroTik" right={<Badge s={d.srvOn ? status : st('unknown')} />}>
      <div className="pb" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {rs.configured && (rs.connected && rs.info
          ? <p className="f-msg" style={{ margin: 0 }}>Conectado con <b>{rs.info.model || RouterKindName[rs.kind] || 'el router'}</b>{rs.info.firmware ? ' · ' + rs.info.firmware : ''}{rs.info.uptimeSec ? ' · encendido hace ' + dur(rs.info.uptimeSec) : ''} · conoce {rs.leases} equipos{rs.wifi ? ' · ' + rs.wifiClients + ' por Wi-Fi' : ''}{rs.blocked.length ? ' · ' + rs.blocked.length + ' sin Internet' : ''}.
              {readOnly ? ' Usuario de solo lectura: Umbral muestra los equipos, pero no puede quitar Internet ni reiniciar el router.' : !rs.caps.block ? ' Este usuario no puede quitar Internet a un equipo.' : !rs.caps.reboot ? ' Este usuario no puede reiniciar el router.' : ''}
              {!rs.wifi ? ' No puede leer los clientes Wi-Fi.' : ''}</p>
          : <p className="f-msg bad" style={{ margin: 0 }}>{rs.error}</p>)}
        <div>
          <span className="f-l" style={{ display: 'block', marginBottom: 6 }}>Tipo de router</span>
          <Seg label="Tipo de router" value={kind} onChange={pick} options={[['', 'Sin integración'], ['openwrt', 'OpenWrt'], ['mikrotik', 'MikroTik']]} />
          {!kind && found?.kind && (
            <p className="f-msg" role="status" style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
              <span><Icon name="check" style={{ width: 14, height: 14, verticalAlign: '-2px', color: 'var(--ok)' }} /> Tu router ({found.gateway}) es un <b>{RouterKindName[found.kind]}</b> con API en <span className="mono">{found.url}</span>.</span>
              <button className="btn btn-sm btn-primary" onClick={() => { const k = found.kind as 'openwrt' | 'mikrotik'; setMsg(null); setF({ kind: k, url: found.url, user: GUIDE[k].user, insecure: found.insecure }); }}>Configurarlo</button>
            </p>
          )}
          {!kind && !found?.kind && <p className="f-msg">{found?.gateway ? 'Tu router (' + found.gateway + ') no tiene una API que Umbral sepa usar. ' : ''}El router de la mayoría de proveedores no la tiene. Si usas uno con OpenWrt o MikroTik, configúralo aquí y verás los nombres de los equipos y quién está conectado por Wi-Fi; con un usuario con permisos, también podrás quitar Internet a un dispositivo y reiniciar el router.</p>}
        </div>
        {g && (
          <>
            <div className="form-grid">
              <div className="field"><label className="f-l" htmlFor="rt-u">Dirección</label>
                <input id="rt-u" className="inp mono" value={f.url} onChange={(e) => setF({ ...f, url: e.target.value.trim() })} placeholder={g.url} spellCheck={false} autoComplete="off" /></div>
              <div className="field"><label className="f-l" htmlFor="rt-n">Usuario</label>
                <input id="rt-n" className="inp mono" value={f.user} onChange={(e) => setF({ ...f, user: e.target.value.trim() })} placeholder={g.user} spellCheck={false} autoComplete="off" /></div>
              <div className="field"><label className="f-l" htmlFor="rt-p">Contraseña</label>
                <input id="rt-p" className="inp" type="password" value={pass} onChange={(e) => setPass(e.target.value)} placeholder={rs.hasPassword ? 'Guardada. Escribe otra para cambiarla' : ''} autoComplete="new-password" /></div>
            </div>
            <label className="small" style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
              <input type="checkbox" checked={f.insecure} onChange={(e) => setF({ ...f, insecure: e.target.checked })} style={{ accentColor: 'var(--accent)' }} />
              Aceptar el certificado del router aunque sea autofirmado <span className="muted">(habitual en routers de casa)</span>
            </label>
            <ul className="small muted" style={{ margin: 0, paddingLeft: 18 }}>{g.steps.map((x) => <li key={x}>{x}</li>)}</ul>
            {kind === 'openwrt' && (
              <details className="small">
                <summary style={{ cursor: 'pointer' }}>Crear un usuario de solo lectura en OpenWrt</summary>
                <p className="muted" style={{ margin: '8px 0' }}>Entra al router por SSH y pega estas órdenes, cambiando LA-CONTRASEÑA por la que quieras. Después, aquí, usa el usuario <span className="mono">umbral</span> y esa contraseña.</p>
                <pre className="mono" style={{ margin: 0, padding: 12, overflowX: 'auto', background: 'var(--fill)', borderRadius: 10, fontSize: 12, userSelect: 'all' }}>{OPENWRT_READONLY}</pre>
              </details>
            )}
          </>
        )}
        {msg && <p className={'f-msg' + (msg.ok ? '' : ' bad')} role="status" style={{ margin: 0 }}>{msg.ok && <Icon name="check" style={{ width: 14, height: 14, verticalAlign: '-2px', color: 'var(--ok)' }} />} {msg.text}</p>}
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          {kind && <button className="btn" onClick={() => void test()} disabled={busy || !!blocked || !complete}>{busy ? 'Probando…' : 'Probar conexión'}</button>}
          {kind && <button className="btn btn-primary" onClick={() => void save()} disabled={busy || !!blocked || !complete || !dirty}>Guardar</button>}
          {rs.configured && <button className="btn btn-quiet btn-danger" onClick={remove} disabled={busy || !!blocked} style={{ marginLeft: 'auto' }}>Quitar integración</button>}
        </div>
      </div>
    </Panel>
  );
}
