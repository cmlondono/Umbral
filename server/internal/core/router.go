package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

/* Integración con el router. Cada modelo es un controlador con las mismas
 * operaciones; hoy hay dos:
 *  - OpenWrt, por ubus (JSON-RPC en /ubus, el mismo que usa LuCI);
 *  - MikroTik RouterOS 7, por su API REST (/rest).
 * Lo que da al panel: modelo y versión, los equipos que el router conoce (DHCP
 * y, en OpenWrt, también los de IP fija), quién está conectado por Wi-Fi con
 * su banda y señal, bloquear o desbloquear el acceso a Internet de un equipo
 * por su MAC y reiniciar el router. Lo que el usuario del router no tenga
 * permiso para hacer no se ofrece: basta un usuario de solo lectura para ver
 * los equipos. La contraseña vive en secrets/router.json. */

type RouterInfo struct {
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	Uptime   int64  `json:"uptimeSec"`
	Hostname string `json:"hostname"`
}

type RouterLease struct {
	MAC  string `json:"mac"`
	IP   string `json:"ip"`
	Name string `json:"name"`
}

// WifiClient es un equipo asociado ahora mismo a una red Wi-Fi del router.
type WifiClient struct {
	MAC    string `json:"mac"`
	Band   string `json:"band"`   // «2,4 GHz», «5 GHz», «6 GHz» o vacío
	Signal *int   `json:"signal"` // dBm
}

// RouterCaps: lo que el usuario del router puede hacer además de leer.
type RouterCaps struct {
	Block  bool `json:"block"`
	Reboot bool `json:"reboot"`
}

type routerDriver interface {
	Info(ctx context.Context) (RouterInfo, error)
	Leases(ctx context.Context) ([]RouterLease, error)
	// Wifi devuelve los clientes asociados; error si el router no deja leerlos.
	Wifi(ctx context.Context) ([]WifiClient, error)
	Caps(ctx context.Context) RouterCaps
	Blocked(ctx context.Context) ([]string, error)
	Block(ctx context.Context, mac string) error
	Unblock(ctx context.Context, mac string) error
	Reboot(ctx context.Context) error
}

type RouterState struct {
	Configured  bool        `json:"configured"`
	Kind        string      `json:"kind"`
	Connected   bool        `json:"connected"`
	Error       string      `json:"error"`
	Info        *RouterInfo `json:"info"`
	Blocked     []string    `json:"blocked"`
	Leases      int         `json:"leases"`
	Wifi        bool        `json:"wifi"` // el router deja leer sus clientes Wi-Fi
	WifiClients int         `json:"wifiClients"`
	Caps        RouterCaps  `json:"caps"`
	CheckedAt   *time.Time  `json:"checkedAt"`
	HasPass     bool        `json:"hasPassword"`
}

// RouterData es lo que el escaneo de la red toma del router.
type RouterData struct {
	Names   map[string]string     // MAC → nombre
	IPs     map[string]string     // MAC → IP
	Wifi    map[string]WifiClient // MAC → cliente Wi-Fi
	Blocked []string
}

var RouterKinds = map[string]string{"openwrt": "OpenWrt", "mikrotik": "MikroTik RouterOS 7"}

type routerSecret struct {
	Password string `json:"password"`
}

type Router struct {
	mu   sync.Mutex
	st   RouterState
	sec  routerSecret
	f    jsonFile[routerSecret]
	data RouterData
}

func newRouter(dataDir string) *Router {
	r := &Router{st: RouterState{Blocked: []string{}}}
	r.f.path = filepath.Join(dataDir, "secrets", "router.json")
	_ = r.f.Load(&r.sec)
	return r
}

func (r *Router) SetPassword(p *string) error {
	if p == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sec.Password = *p
	return r.f.Save(r.sec)
}

func (r *Router) State() RouterState {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.st
	s.Blocked = append([]string{}, r.st.Blocked...)
	s.HasPass = r.sec.Password != ""
	return s
}

// Data devuelve lo último leído del router (los mapas no se modifican después:
// Refresh los sustituye enteros).
func (r *Router) Data() RouterData {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.data
	d.Blocked = append([]string{}, r.st.Blocked...)
	return d
}

func (r *Router) driver(c RouterConfig) (routerDriver, error) {
	r.mu.Lock()
	pass := r.sec.Password
	r.mu.Unlock()
	if c.Kind == "" {
		return nil, errors.New("El router no está configurado.")
	}
	if pass == "" {
		return nil, errors.New("Falta la contraseña del router.")
	}
	hc := &http.Client{Timeout: 12 * time.Second}
	if c.Insecure {
		// Muchos routers usan un certificado propio; el usuario lo acepta a sabiendas.
		hc.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	base := strings.TrimRight(c.URL, "/")
	switch c.Kind {
	case "openwrt":
		return &openwrt{base: base, user: c.User, pass: pass, hc: hc}, nil
	case "mikrotik":
		return &mikrotik{base: base, user: c.User, pass: pass, hc: hc}, nil
	}
	return nil, errors.New("Tipo de router desconocido.")
}

// Refresh lee el estado del router (cada minuto y con «Actualizar»).
func (r *Router) Refresh(c RouterConfig) {
	now := time.Now()
	st := RouterState{Configured: c.Kind != "", Kind: c.Kind, Blocked: []string{}, CheckedAt: &now}
	data := RouterData{Names: map[string]string{}, IPs: map[string]string{}, Wifi: map[string]WifiClient{}}
	if c.Kind != "" {
		if d, err := r.driver(c); err != nil {
			st.Error = err.Error()
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			info, err := d.Info(ctx)
			if err == nil {
				st.Connected, st.Info = true, &info
				// Cada lectura es independiente: un usuario de solo lectura puede
				// no tener permiso para alguna y el resto sigue sirviendo.
				if ls, e := d.Leases(ctx); e == nil {
					st.Leases = len(ls)
					for _, l := range ls {
						mac := strings.ToUpper(l.MAC)
						if l.Name != "" && l.Name != "*" {
							data.Names[mac] = l.Name
						}
						if l.IP != "" {
							data.IPs[mac] = l.IP
						}
					}
				}
				if ws, e := d.Wifi(ctx); e == nil {
					st.Wifi, st.WifiClients = true, len(ws)
					for _, w := range ws {
						data.Wifi[strings.ToUpper(w.MAC)] = w
					}
				}
				if b, e := d.Blocked(ctx); e == nil {
					st.Blocked = b
				}
				st.Caps = d.Caps(ctx)
			} else {
				st.Error = err.Error()
			}
			cancel()
		}
	}
	r.mu.Lock()
	r.st, r.data = st, data
	r.mu.Unlock()
}

// RouterTest: lo que se ve al probar una configuración, para que el panel
// diga qué podrá hacer Umbral con ese usuario antes de guardarla.
type RouterTest struct {
	RouterInfo
	Leases int        `json:"leases"` // -1 si no deja leerlos
	Wifi   int        `json:"wifi"`   // -1 si no deja leerlos
	Caps   RouterCaps `json:"caps"`
}

// Test prueba una configuración antes de guardarla.
func (r *Router) Test(c RouterConfig, pass *string) (RouterTest, error) {
	tmp := &Router{sec: r.sec}
	if pass != nil {
		tmp.sec.Password = *pass
	}
	d, err := tmp.driver(c)
	if err != nil {
		return RouterTest{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := d.Info(ctx)
	if err != nil {
		return RouterTest{}, err
	}
	t := RouterTest{RouterInfo: info, Leases: -1, Wifi: -1, Caps: d.Caps(ctx)}
	if ls, e := d.Leases(ctx); e == nil {
		t.Leases = len(ls)
	}
	if ws, e := d.Wifi(ctx); e == nil {
		t.Wifi = len(ws)
	}
	return t, nil
}

func (r *Router) Do(c RouterConfig, op, mac string) error {
	d, err := r.driver(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	caps := d.Caps(ctx)
	switch op {
	case "block", "unblock":
		if !caps.Block {
			return errors.New("El usuario del router no tiene permiso para cambiar el cortafuegos.")
		}
		hw, err := net.ParseMAC(mac)
		if err != nil {
			return errors.New("MAC no válida.")
		}
		mac = strings.ToUpper(hw.String())
		if op == "block" {
			err = d.Block(ctx, mac)
		} else {
			err = d.Unblock(ctx, mac)
		}
		if err == nil {
			if b, e := d.Blocked(ctx); e == nil {
				r.mu.Lock()
				r.st.Blocked = b
				r.mu.Unlock()
			}
		}
		return err
	case "reboot":
		if !caps.Reboot {
			return errors.New("El usuario del router no tiene permiso para reiniciarlo.")
		}
		return d.Reboot(ctx)
	}
	return errors.New("Operación desconocida.")
}

func ValidRouter(c RouterConfig) error {
	if c.Kind == "" {
		return nil
	}
	if RouterKinds[c.Kind] == "" {
		return errors.New("Tipo de router desconocido.")
	}
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("La dirección del router debe ser como https://192.168.1.1.")
	}
	if strings.TrimSpace(c.User) == "" {
		return errors.New("Falta el usuario del router.")
	}
	return nil
}

// RouterDetect es lo que se encuentra en la puerta de enlace.
type RouterDetect struct {
	Gateway  string `json:"gateway"`
	Kind     string `json:"kind"` // vacío si no tiene una API que Umbral sepa usar
	URL      string `json:"url"`
	Insecure bool   `json:"insecure"` // usa un certificado propio
}

// DetectRouter mira si la puerta de enlace responde como OpenWrt (ubus) o
// como MikroTik (REST), primero por HTTPS y después por HTTP. Solo pregunta
// a la puerta de enlace y sin credenciales.
func DetectRouter(gateway string) RouterDetect {
	out := RouterDetect{Gateway: gateway}
	if net.ParseIP(gateway) == nil {
		return out
	}
	host := gateway
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	strict := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	loose := &http.Client{Timeout: 4 * time.Second, CheckRedirect: strict.CheckRedirect,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	for _, base := range []string{"https://" + host, "http://" + host} {
		hc, insecure := strict, false
		if strings.HasPrefix(base, "https") {
			// Se prueba con el certificado verificado; si no es de confianza,
			// se repite aceptándolo y se avisa.
			res, err := strict.Get(base + "/")
			if err != nil {
				if !strings.Contains(err.Error(), "certificate") && !strings.Contains(err.Error(), "x509") {
					continue
				}
				hc, insecure = loose, true
			} else {
				res.Body.Close()
			}
		}
		if kind := probeRouter(hc, base); kind != "" {
			out.Kind, out.URL, out.Insecure = kind, base, insecure
			return out
		}
	}
	return out
}

func probeRouter(hc *http.Client, base string) string {
	body := `{"jsonrpc":"2.0","id":1,"method":"call","params":["` + ubusNull + `","session","access",{}]}`
	if res, err := hc.Post(base+"/ubus", "application/json", strings.NewReader(body)); err == nil {
		var r struct {
			JSONRPC string `json:"jsonrpc"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&r)
		res.Body.Close()
		if r.JSONRPC == "2.0" {
			return "openwrt"
		}
	}
	if res, err := hc.Get(base + "/rest/system/resource"); err == nil {
		res.Body.Close()
		if res.StatusCode == 401 && strings.HasPrefix(res.Header.Get("WWW-Authenticate"), "Basic") {
			return "mikrotik"
		}
	}
	return ""
}

func netErr(base string, err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "certificate"):
		return errors.New("El certificado del router no es de confianza. Si es el suyo propio, marca «Aceptar el certificado del router».")
	case strings.Contains(s, "refused"):
		return errors.New("El router rechazó la conexión en " + base + ". Revisa la dirección y que su API esté activada.")
	case strings.Contains(s, "timeout"), strings.Contains(s, "deadline"):
		return errors.New("El router no responde en " + base + ".")
	}
	return errors.New("No se pudo conectar con el router: " + s)
}

/* ---------- OpenWrt (ubus) ---------- */

type openwrt struct {
	base, user, pass string
	hc               *http.Client
	sid              string
}

const ubusNull = "00000000000000000000000000000000"

func (o *openwrt) call(ctx context.Context, obj, method string, args any, out any) error {
	if o.sid == "" && !(obj == "session" && method == "login") {
		if err := o.login(ctx); err != nil {
			return err
		}
	}
	sid := o.sid
	if sid == "" {
		sid = ubusNull
	}
	if args == nil {
		args = map[string]any{}
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "call", "params": []any{sid, obj, method, args}})
	req, _ := http.NewRequestWithContext(ctx, "POST", o.base+"/ubus", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := o.hc.Do(req)
	if err != nil {
		return netErr(o.base, err)
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return errors.New("El router no tiene la API ubus en " + o.base + "/ubus. ¿Es OpenWrt con LuCI?")
	}
	var r struct {
		Result []json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
		return errors.New("Respuesta del router no válida.")
	}
	if r.Error != nil {
		return errors.New("El router respondió: " + r.Error.Message)
	}
	if len(r.Result) == 0 {
		return errors.New("Respuesta del router vacía.")
	}
	var code int
	_ = json.Unmarshal(r.Result[0], &code)
	if code != 0 {
		return &ubusError{code: code, obj: obj, method: method}
	}
	if out != nil && len(r.Result) > 1 {
		return json.Unmarshal(r.Result[1], out)
	}
	return nil
}

// ubusError es un código de estado de ubus distinto de 0.
type ubusError struct {
	code        int
	obj, method string
}

func (e *ubusError) Error() string {
	switch e.code {
	case 6:
		return fmt.Sprintf("El usuario del router no tiene permiso para %s.%s.", e.obj, e.method)
	case 4:
		if e.obj == "luci-rpc" {
			return fmt.Sprintf("El router no tiene %s.%s (instala luci-mod-rpc).", e.obj, e.method)
		}
		return fmt.Sprintf("El router no tiene %s.%s.", e.obj, e.method)
	}
	return fmt.Sprintf("El router devolvió el código %d en %s.%s.", e.code, e.obj, e.method)
}

// ubusMissing: sin permiso o sin ese método; el resto del router sí responde.
func ubusMissing(err error) bool {
	var u *ubusError
	return errors.As(err, &u) && (u.code == 6 || u.code == 4)
}

func (o *openwrt) login(ctx context.Context) error {
	var r struct {
		Session string `json:"ubus_rpc_session"`
	}
	err := o.call(ctx, "session", "login", map[string]string{"username": o.user, "password": o.pass}, &r)
	if err != nil {
		if ubusMissing(err) {
			return errors.New("Usuario o contraseña del router incorrectos.")
		}
		return err
	}
	if r.Session == "" {
		return errors.New("Usuario o contraseña del router incorrectos.")
	}
	o.sid = r.Session
	return nil
}

func (o *openwrt) Info(ctx context.Context) (RouterInfo, error) {
	var b struct {
		Model    string
		Hostname string
		Release  struct{ Description string }
	}
	// Sin permiso para system.board el router sigue conectado (la sesión ya
	// se abrió): solo falta el modelo.
	if err := o.call(ctx, "system", "board", nil, &b); err != nil && !ubusMissing(err) {
		return RouterInfo{}, err
	}
	var i struct{ Uptime int64 }
	_ = o.call(ctx, "system", "info", nil, &i)
	return RouterInfo{Model: b.Model, Firmware: b.Release.Description, Uptime: i.Uptime, Hostname: b.Hostname}, nil
}

// Leases junta las concesiones DHCP con las pistas de LuCI (getHostHints),
// que también conocen los equipos con IP fija. Basta con que una funcione.
func (o *openwrt) Leases(ctx context.Context) ([]RouterLease, error) {
	var r struct {
		Leases []struct {
			Hostname, Macaddr, Ipaddr string
		} `json:"dhcp_leases"`
	}
	errL := o.call(ctx, "luci-rpc", "getDHCPLeases", nil, &r)
	var hints map[string]struct {
		Name    string   `json:"name"`
		IPAddrs []string `json:"ipaddrs"`
	}
	errH := o.call(ctx, "luci-rpc", "getHostHints", nil, &hints)
	if errL != nil && errH != nil {
		return nil, errL
	}
	byMAC := map[string]*RouterLease{}
	var order []string
	add := func(mac, ip, name string) {
		hw, err := net.ParseMAC(mac)
		if err != nil {
			return
		}
		mac = strings.ToUpper(hw.String())
		l := byMAC[mac]
		if l == nil {
			l = &RouterLease{MAC: mac}
			byMAC[mac] = l
			order = append(order, mac)
		}
		if l.IP == "" {
			l.IP = ip
		}
		if l.Name == "" && name != "*" {
			l.Name = name
		}
	}
	for _, l := range r.Leases {
		add(l.Macaddr, l.Ipaddr, l.Hostname)
	}
	for mac, h := range hints {
		ip := ""
		if len(h.IPAddrs) > 0 {
			ip = h.IPAddrs[0]
		}
		add(mac, ip, h.Name)
	}
	out := make([]RouterLease, 0, len(order))
	for _, m := range order {
		out = append(out, *byMAC[m])
	}
	return out, nil
}

// Wifi recorre las radios del router (iwinfo) y junta sus clientes asociados.
func (o *openwrt) Wifi(ctx context.Context) ([]WifiClient, error) {
	var devs struct {
		Devices []string `json:"devices"`
	}
	if err := o.call(ctx, "iwinfo", "devices", nil, &devs); err != nil {
		return nil, err
	}
	out := []WifiClient{}
	read := 0
	for _, dev := range devs.Devices {
		var info struct {
			Mode      string `json:"mode"`
			Frequency int    `json:"frequency"`
		}
		_ = o.call(ctx, "iwinfo", "info", map[string]string{"device": dev}, &info)
		// Solo los puntos de acceso: una radio en modo cliente o malla no tiene
		// equipos de la casa asociados.
		if info.Mode != "" && info.Mode != "Master" {
			continue
		}
		var al struct {
			Results []struct {
				MAC    string `json:"mac"`
				Signal int    `json:"signal"`
			} `json:"results"`
		}
		if err := o.call(ctx, "iwinfo", "assoclist", map[string]string{"device": dev}, &al); err != nil {
			continue
		}
		read++
		for _, c := range al.Results {
			w := WifiClient{MAC: strings.ToUpper(c.MAC), Band: bandFromMHz(info.Frequency)}
			if c.Signal != 0 {
				s := c.Signal
				w.Signal = &s
			}
			out = append(out, w)
		}
	}
	if read == 0 && len(devs.Devices) > 0 {
		return nil, errors.New("No se pudieron leer los clientes Wi-Fi.")
	}
	return out, nil
}

func bandFromMHz(f int) string {
	switch {
	case f == 0:
		return ""
	case f < 3000:
		return "2,4 GHz"
	case f < 5925:
		return "5 GHz"
	}
	return "6 GHz"
}

// Caps pregunta a rpcd qué permite la sesión (session.access está abierto a
// cualquier sesión). Si no responde, se supone acceso completo, como root.
func (o *openwrt) Caps(ctx context.Context) RouterCaps {
	if o.sid == "" {
		if err := o.login(ctx); err != nil {
			return RouterCaps{Block: true, Reboot: true}
		}
	}
	can := func(scope, obj, fn string) (bool, error) {
		var r struct {
			Access bool `json:"access"`
		}
		err := o.call(ctx, "session", "access", map[string]string{"ubus_rpc_session": o.sid, "scope": scope, "object": obj, "function": fn}, &r)
		return r.Access, err
	}
	all := func(checks ...[3]string) (bool, error) {
		for _, c := range checks {
			ok, err := can(c[0], c[1], c[2])
			if err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	}
	block, err := all([3]string{"ubus", "uci", "add"}, [3]string{"ubus", "uci", "delete"}, [3]string{"ubus", "uci", "commit"}, [3]string{"uci", "firewall", "write"})
	if err != nil {
		return RouterCaps{Block: true, Reboot: true}
	}
	reboot, err := can("ubus", "system", "reboot")
	if err != nil {
		return RouterCaps{Block: true, Reboot: true}
	}
	return RouterCaps{Block: block, Reboot: reboot}
}

const owPrefix = "umbral-bloqueo-"

func (o *openwrt) rules(ctx context.Context) (map[string]map[string]any, error) {
	var r struct {
		Values map[string]map[string]any `json:"values"`
	}
	if err := o.call(ctx, "uci", "get", map[string]string{"config": "firewall", "type": "rule"}, &r); err != nil {
		return nil, err
	}
	return r.Values, nil
}

func (o *openwrt) Blocked(ctx context.Context) ([]string, error) {
	rs, err := o.rules(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, v := range rs {
		if n, _ := v["name"].(string); strings.HasPrefix(n, owPrefix) {
			if m, _ := v["src_mac"].(string); m != "" {
				out = append(out, strings.ToUpper(m))
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func (o *openwrt) apply(ctx context.Context) error {
	if err := o.call(ctx, "uci", "commit", map[string]string{"config": "firewall"}, nil); err != nil {
		return err
	}
	// uci commit por ubus ya avisa a procd; recargar el cortafuegos lo hace inmediato.
	if err := o.call(ctx, "luci", "setInitAction", map[string]string{"name": "firewall", "action": "reload"}, nil); err != nil {
		_ = o.call(ctx, "file", "exec", map[string]any{"command": "/etc/init.d/firewall", "params": []string{"reload"}}, nil)
	}
	return nil
}

func (o *openwrt) Block(ctx context.Context, mac string) error {
	if b, err := o.Blocked(ctx); err == nil && contains(b, mac) {
		return nil
	}
	vals := map[string]any{"name": owPrefix + strings.ReplaceAll(mac, ":", ""), "src": "lan", "dest": "wan", "src_mac": mac, "proto": "all", "target": "REJECT"}
	if err := o.call(ctx, "uci", "add", map[string]any{"config": "firewall", "type": "rule", "values": vals}, nil); err != nil {
		return err
	}
	return o.apply(ctx)
}

func (o *openwrt) Unblock(ctx context.Context, mac string) error {
	rs, err := o.rules(ctx)
	if err != nil {
		return err
	}
	n := 0
	for sec, v := range rs {
		name, _ := v["name"].(string)
		m, _ := v["src_mac"].(string)
		if strings.HasPrefix(name, owPrefix) && strings.EqualFold(m, mac) {
			if err := o.call(ctx, "uci", "delete", map[string]string{"config": "firewall", "section": sec}, nil); err != nil {
				return err
			}
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return o.apply(ctx)
}

func (o *openwrt) Reboot(ctx context.Context) error {
	return o.call(ctx, "system", "reboot", nil, nil)
}

/* ---------- MikroTik RouterOS 7 (REST) ---------- */

type mikrotik struct {
	base, user, pass string
	hc               *http.Client
}

const mtComment = "umbral-bloqueo"

func (m *mikrotik) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, m.base+"/rest"+path, rd)
	req.SetBasicAuth(m.user, m.pass)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := m.hc.Do(req)
	if err != nil {
		return netErr(m.base, err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 401:
		return errors.New("Usuario o contraseña del router incorrectos.")
	case res.StatusCode == 404 && path == "/system/resource":
		return errors.New("El router no tiene la API REST en " + m.base + "/rest. Necesita RouterOS 7 con el servicio www o www-ssl activo.")
	case res.StatusCode >= 300:
		var e struct{ Message, Detail string }
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&e)
		return errors.New("El router respondió: " + strings.TrimSpace(e.Message+" "+e.Detail))
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
	}
	return nil
}

func (m *mikrotik) Info(ctx context.Context) (RouterInfo, error) {
	var r map[string]string
	if err := m.do(ctx, "GET", "/system/resource", nil, &r); err != nil {
		return RouterInfo{}, err
	}
	var id map[string]string
	_ = m.do(ctx, "GET", "/system/identity", nil, &id)
	return RouterInfo{Model: r["board-name"], Firmware: "RouterOS " + r["version"], Uptime: parseROSDuration(r["uptime"]), Hostname: id["name"]}, nil
}

// parseROSDuration convierte «1w2d3h4m5s» en segundos.
func parseROSDuration(s string) int64 {
	var total, n int64
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			n = n*10 + int64(c-'0')
		default:
			total += n * map[rune]int64{'w': 604800, 'd': 86400, 'h': 3600, 'm': 60, 's': 1}[c]
			n = 0
		}
	}
	return total
}

func (m *mikrotik) Leases(ctx context.Context) ([]RouterLease, error) {
	var r []map[string]string
	if err := m.do(ctx, "GET", "/ip/dhcp-server/lease", nil, &r); err != nil {
		return nil, err
	}
	out := make([]RouterLease, 0, len(r))
	for _, l := range r {
		name := l["host-name"]
		if c := l["comment"]; c != "" {
			name = c
		}
		out = append(out, RouterLease{MAC: strings.ToUpper(l["mac-address"]), IP: l["address"], Name: name})
	}
	return out, nil
}

// Wifi lee la tabla de registro del paquete Wi-Fi que tenga el router: wifi
// (RouterOS 7.13+), wifiwave2 (7.1 a 7.12) o wireless (el clásico).
func (m *mikrotik) Wifi(ctx context.Context) ([]WifiClient, error) {
	var lastErr error
	for _, p := range []string{"/interface/wifi/registration-table", "/interface/wifiwave2/registration-table", "/interface/wireless/registration-table"} {
		var r []map[string]string
		if err := m.do(ctx, "GET", p, nil, &r); err != nil {
			lastErr = err
			continue
		}
		out := make([]WifiClient, 0, len(r))
		for _, c := range r {
			w := WifiClient{MAC: strings.ToUpper(c["mac-address"]), Band: rosBand(c["band"])}
			sig := c["signal"]
			if sig == "" {
				sig = c["signal-strength"] // wireless: «-52» o «-52@6Mbps»
			}
			if i := strings.IndexByte(sig, '@'); i >= 0 {
				sig = sig[:i]
			}
			var s int
			if _, err := fmt.Sscan(sig, &s); err == nil && s != 0 {
				w.Signal = &s
			}
			out = append(out, w)
		}
		return out, nil
	}
	return nil, lastErr
}

// rosBand convierte «5ghz-ax» en «5 GHz».
func rosBand(b string) string {
	switch {
	case strings.HasPrefix(b, "2ghz"):
		return "2,4 GHz"
	case strings.HasPrefix(b, "5ghz"):
		return "5 GHz"
	case strings.HasPrefix(b, "6ghz"):
		return "6 GHz"
	}
	return ""
}

// Caps mira las políticas del grupo del usuario. Si no se pueden leer, se
// supone acceso completo.
func (m *mikrotik) Caps(ctx context.Context) RouterCaps {
	full := RouterCaps{Block: true, Reboot: true}
	var us []map[string]string
	if err := m.do(ctx, "GET", "/user?name="+url.QueryEscape(m.user), nil, &us); err != nil || len(us) == 0 {
		return full
	}
	var gs []map[string]string
	if err := m.do(ctx, "GET", "/user/group?name="+url.QueryEscape(us[0]["group"]), nil, &gs); err != nil || len(gs) == 0 {
		return full
	}
	has := map[string]bool{}
	for _, p := range strings.Split(gs[0]["policy"], ",") {
		has[strings.TrimSpace(p)] = true
	}
	return RouterCaps{Block: has["write"], Reboot: has["reboot"]}
}

func (m *mikrotik) filters(ctx context.Context) ([]map[string]string, error) {
	var r []map[string]string
	err := m.do(ctx, "GET", "/ip/firewall/filter", nil, &r)
	return r, err
}

func (m *mikrotik) Blocked(ctx context.Context) ([]string, error) {
	fs, err := m.filters(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range fs {
		if f["comment"] == mtComment && f["src-mac-address"] != "" {
			out = append(out, strings.ToUpper(f["src-mac-address"]))
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *mikrotik) Block(ctx context.Context, mac string) error {
	fs, err := m.filters(ctx)
	if err != nil {
		return err
	}
	rule := map[string]string{"chain": "forward", "src-mac-address": mac, "action": "drop", "comment": mtComment}
	for _, f := range fs {
		if f["comment"] == mtComment && strings.EqualFold(f["src-mac-address"], mac) {
			return nil
		}
	}
	// La regla va la primera de la cadena forward para que nada la adelante.
	for _, f := range fs {
		if f["chain"] == "forward" && f[".id"] != "" {
			rule["place-before"] = f[".id"]
			break
		}
	}
	return m.do(ctx, "PUT", "/ip/firewall/filter", rule, nil)
}

func (m *mikrotik) Unblock(ctx context.Context, mac string) error {
	fs, err := m.filters(ctx)
	if err != nil {
		return err
	}
	for _, f := range fs {
		if f["comment"] == mtComment && strings.EqualFold(f["src-mac-address"], mac) {
			if err := m.do(ctx, "DELETE", "/ip/firewall/filter/"+url.PathEscape(f[".id"]), nil, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *mikrotik) Reboot(ctx context.Context) error {
	err := m.do(ctx, "POST", "/system/reboot", map[string]string{}, nil)
	// El router corta la conexión al reiniciarse: no es un error.
	if err != nil && strings.Contains(err.Error(), "No se pudo conectar") {
		return nil
	}
	return err
}
