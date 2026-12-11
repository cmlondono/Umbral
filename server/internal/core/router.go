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

type RouterInfo struct {
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	Uptime   int64  `json:"uptimeSec"`
	Hostname string `json:"hostname"`
	Clock    string `json:"clock"`
}

type RouterLease struct {
	MAC  string `json:"mac"`
	IP   string `json:"ip"`
	Name string `json:"name"`
	Hint bool   `json:"-"`
}

type RouterNet struct {
	Name   string `json:"name"`
	VLAN   int    `json:"vlan"`
	Subnet string `json:"subnet"`
	Up     bool   `json:"up"`
}

type SchedWindow struct {
	Start string `json:"start"`
	Stop  string `json:"stop"`
	Days  []int  `json:"days"`
}

type WifiClient struct {
	MAC    string `json:"mac"`
	Band   string `json:"band"`
	Signal *int   `json:"signal"`
}

type RouterCaps struct {
	Block  bool `json:"block"`
	Reboot bool `json:"reboot"`
}

type routerDriver interface {
	Info(ctx context.Context) (RouterInfo, error)
	Leases(ctx context.Context) ([]RouterLease, error)
	Wifi(ctx context.Context) ([]WifiClient, error)
	Caps(ctx context.Context) RouterCaps
	Networks(ctx context.Context) ([]RouterNet, error)
	Blocked(ctx context.Context) ([]string, error)
	Scheduled(ctx context.Context) (map[string][]schedSeg, error)
	SetSchedule(ctx context.Context, mac string, ws []SchedWindow) error
	Block(ctx context.Context, mac string) error
	Unblock(ctx context.Context, mac string) error
	Reboot(ctx context.Context) error
}

type RouterState struct {
	Configured   bool                     `json:"configured"`
	Kind         string                   `json:"kind"`
	Connected    bool                     `json:"connected"`
	Error        string                   `json:"error"`
	Info         *RouterInfo              `json:"info"`
	Blocked      []string                 `json:"blocked"`
	Leases       int                      `json:"leases"`
	Wifi         bool                     `json:"wifi"`
	WifiClients  int                      `json:"wifiClients"`
	Caps         RouterCaps               `json:"caps"`
	Networks     []RouterNet              `json:"networks"`
	Schedules    map[string][]SchedWindow `json:"schedules"`
	SchedRead    bool                     `json:"schedRead"`
	SchedApplied []string                 `json:"schedApplied"`
	SchedDiffer  []string                 `json:"schedDiffer"`
	CheckedAt    *time.Time               `json:"checkedAt"`
	HasPass      bool                     `json:"hasPassword"`
}

type RouterData struct {
	Names   map[string]string
	IPs     map[string]string
	Wifi    map[string]WifiClient
	Leased  map[string]bool
	Nets    []RouterNet
	Blocked []string
}

var RouterKinds = map[string]string{"openwrt": "OpenWrt", "mikrotik": "MikroTik RouterOS 7"}

type routerSecret struct {
	Password string `json:"password"`
}

type Router struct {
	mu    sync.Mutex
	st    RouterState
	sec   routerSecret
	f     jsonFile[routerSecret]
	data  RouterData
	sched map[string][]SchedWindow
	sf    jsonFile[map[string][]SchedWindow]
}

func newRouter(dataDir string) *Router {
	r := &Router{st: RouterState{Blocked: []string{}}, sched: map[string][]SchedWindow{}}
	r.f.path = filepath.Join(dataDir, "secrets", "router.json")
	_ = r.f.Load(&r.sec)
	r.sf.path = filepath.Join(dataDir, "router-horarios.json")
	_ = r.sf.Load(&r.sched)
	if r.sched == nil {
		r.sched = map[string][]SchedWindow{}
	}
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
	s.Networks = append([]RouterNet{}, r.st.Networks...)
	s.SchedApplied = append([]string{}, r.st.SchedApplied...)
	s.SchedDiffer = append([]string{}, r.st.SchedDiffer...)
	s.Schedules = make(map[string][]SchedWindow, len(r.sched))
	for k, v := range r.sched {
		s.Schedules[k] = v
	}
	s.HasPass = r.sec.Password != ""
	return s
}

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
	st := RouterState{Configured: c.Kind != "", Kind: c.Kind, Blocked: []string{}, Networks: []RouterNet{}, SchedApplied: []string{}, SchedDiffer: []string{}, CheckedAt: &now}
	data := RouterData{Names: map[string]string{}, IPs: map[string]string{}, Wifi: map[string]WifiClient{}, Leased: map[string]bool{}}
	if c.Kind != "" {
		if d, err := r.driver(c); err != nil {
			st.Error = err.Error()
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			info, err := d.Info(ctx)
			if err == nil {
				st.Connected, st.Info = true, &info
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
						if !l.Hint {
							data.Leased[mac] = true
						}
					}
				}
				if ns, e := d.Networks(ctx); e == nil {
					st.Networks, data.Nets = ns, ns
				}
				if sc, e := d.Scheduled(ctx); e == nil {
					st.SchedRead = true
					st.SchedApplied, st.SchedDiffer = r.schedCheck(sc)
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

type RouterTest struct {
	RouterInfo
	Leases int        `json:"leases"`
	Wifi   int        `json:"wifi"`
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

func (r *Router) SetSchedule(c RouterConfig, mac string, ws []SchedWindow) error {
	hw, err := net.ParseMAC(mac)
	if err != nil {
		return errors.New("MAC no válida.")
	}
	mac = strings.ToUpper(hw.String())
	if err := ValidSchedule(ws); err != nil {
		return err
	}
	d, err := r.driver(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if !d.Caps(ctx).Block {
		return errors.New("El usuario del router no tiene permiso para cambiar el cortafuegos.")
	}
	if err := d.SetSchedule(ctx, mac, ws); err != nil {
		return err
	}
	r.mu.Lock()
	if len(ws) == 0 {
		delete(r.sched, mac)
	} else {
		r.sched[mac] = ws
	}
	err = r.sf.Save(r.sched)
	r.mu.Unlock()
	if sc, e := d.Scheduled(ctx); e == nil {
		ok, differ := r.schedCheck(sc)
		r.mu.Lock()
		r.st.SchedRead, r.st.SchedApplied, r.st.SchedDiffer = true, ok, differ
		r.mu.Unlock()
	}
	return err
}

func (r *Router) schedCheck(onRouter map[string][]schedSeg) (applied, differ []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	applied, differ = []string{}, []string{}
	key := func(ss []schedSeg) string {
		l := make([]string, len(ss))
		for i, x := range ss {
			l[i] = fmt.Sprint(x.Start, "-", x.Stop, x.Days)
		}
		sort.Strings(l)
		return strings.Join(l, "|")
	}
	macs := map[string]bool{}
	for m := range r.sched {
		macs[m] = true
	}
	for m := range onRouter {
		macs[m] = true
	}
	for m := range macs {
		switch {
		case key(onRouter[m]) != key(splitSchedule(r.sched[m])):
			differ = append(differ, m)
		case len(r.sched[m]) > 0:
			applied = append(applied, m)
		}
	}
	sort.Strings(applied)
	sort.Strings(differ)
	return applied, differ
}

func ValidSchedule(ws []SchedWindow) error {
	if len(ws) > 6 {
		return errors.New("Como mucho 6 franjas por equipo.")
	}
	for _, w := range ws {
		a, ok1 := parseHM(w.Start)
		b, ok2 := parseHM(w.Stop)
		if !ok1 || !ok2 {
			return errors.New("Las horas deben ser como 22:00.")
		}
		if a == b {
			return errors.New("La hora de inicio y la de fin no pueden ser la misma.")
		}
		if len(w.Days) == 0 {
			return errors.New("Elige al menos un día en cada franja.")
		}
		for _, d := range w.Days {
			if d < 0 || d > 6 {
				return errors.New("Día no válido.")
			}
		}
	}
	return nil
}

func SchedText(ws []SchedWindow) string {
	letters := []string{"D", "L", "M", "X", "J", "V", "S"}
	var out []string
	for _, w := range ws {
		days := append([]int{}, w.Days...)
		sort.Slice(days, func(i, j int) bool { return (days[i]+6)%7 < (days[j]+6)%7 })
		l := make([]string, len(days))
		for i, d := range days {
			l[i] = letters[d]
		}
		out = append(out, w.Start+"–"+w.Stop+" "+strings.Join(l, " "))
	}
	return strings.Join(out, "; ")
}

func parseHM(s string) (int, bool) {
	var h, m int
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

type schedSeg struct {
	Start, Stop string
	Days        []int
}

func splitSchedule(ws []SchedWindow) []schedSeg {
	var out []schedSeg
	for _, w := range ws {
		a, _ := parseHM(w.Start)
		b, _ := parseHM(w.Stop)
		days := append([]int{}, w.Days...)
		sort.Ints(days)
		if a < b {
			out = append(out, schedSeg{w.Start + ":00", w.Stop + ":00", days})
			continue
		}
		next := make([]int, len(days))
		for i, d := range days {
			next[i] = (d + 1) % 7
		}
		sort.Ints(next)
		out = append(out, schedSeg{w.Start + ":00", "23:59:59", days})
		if b > 0 {
			out = append(out, schedSeg{"00:00:00", w.Stop + ":00", next})
		}
	}
	return out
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

type RouterDetect struct {
	Gateway  string `json:"gateway"`
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	Insecure bool   `json:"insecure"`
}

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
	if err := o.call(ctx, "system", "board", nil, &b); err != nil && !ubusMissing(err) {
		return RouterInfo{}, err
	}
	var i struct{ Uptime, Localtime int64 }
	_ = o.call(ctx, "system", "info", nil, &i)
	ri := RouterInfo{Model: b.Model, Firmware: b.Release.Description, Uptime: i.Uptime, Hostname: b.Hostname}
	if i.Localtime > 0 {
		ri.Clock = time.Unix(i.Localtime, 0).UTC().Format("15:04")
	}
	return ri, nil
}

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
	add := func(mac, ip, name string, hint bool) {
		hw, err := net.ParseMAC(mac)
		if err != nil {
			return
		}
		mac = strings.ToUpper(hw.String())
		l := byMAC[mac]
		if l == nil {
			l = &RouterLease{MAC: mac, Hint: hint}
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
		add(l.Macaddr, l.Ipaddr, l.Hostname, false)
	}
	for mac, h := range hints {
		ip := ""
		if len(h.IPAddrs) > 0 {
			ip = h.IPAddrs[0]
		}
		add(mac, ip, h.Name, true)
	}
	out := make([]RouterLease, 0, len(order))
	for _, m := range order {
		out = append(out, *byMAC[m])
	}
	return out, nil
}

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
const owSched = "umbral-horario-"

func (o *openwrt) Networks(ctx context.Context) ([]RouterNet, error) {
	var r struct {
		Interface []struct {
			Interface string `json:"interface"`
			Up        bool   `json:"up"`
			L3Device  string `json:"l3_device"`
			Device    string `json:"device"`
			IPv4      []struct {
				Address string `json:"address"`
				Mask    int    `json:"mask"`
			} `json:"ipv4-address"`
			Route []struct {
				Target string `json:"target"`
				Mask   int    `json:"mask"`
			} `json:"route"`
		} `json:"interface"`
	}
	if err := o.call(ctx, "network.interface", "dump", nil, &r); err != nil {
		return nil, err
	}
	out := []RouterNet{}
	for _, i := range r.Interface {
		if i.Interface == "loopback" || len(i.IPv4) == 0 {
			continue
		}
		wan := false
		for _, rt := range i.Route {
			if rt.Target == "0.0.0.0" && rt.Mask == 0 {
				wan = true
			}
		}
		ip := net.ParseIP(i.IPv4[0].Address)
		if wan || ip == nil || !ip.IsPrivate() {
			continue
		}
		_, n, err := net.ParseCIDR(fmt.Sprintf("%s/%d", ip, i.IPv4[0].Mask))
		if err != nil {
			continue
		}
		dev := i.L3Device
		if dev == "" {
			dev = i.Device
		}
		out = append(out, RouterNet{Name: i.Interface, VLAN: vlanFromDevice(dev), Subnet: n.String(), Up: i.Up})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, nil
}

func vlanFromDevice(dev string) int {
	i := strings.LastIndexByte(dev, '.')
	if i < 0 {
		return 0
	}
	n := 0
	if _, err := fmt.Sscan(dev[i+1:], &n); err != nil || n < 1 || n > 4094 {
		return 0
	}
	return n
}

func (o *openwrt) Scheduled(ctx context.Context) (map[string][]schedSeg, error) {
	rs, err := o.rules(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]schedSeg{}
	for _, v := range rs {
		n, _ := v["name"].(string)
		m, _ := v["src_mac"].(string)
		if !strings.HasPrefix(n, owSched) || m == "" {
			continue
		}
		sg := schedSeg{Days: []int{}}
		sg.Start, _ = v["start_time"].(string)
		sg.Stop, _ = v["stop_time"].(string)
		wd, _ := v["weekdays"].(string)
		for _, d := range strings.Fields(wd) {
			for i, x := range owDays {
				if strings.EqualFold(d, x) {
					sg.Days = append(sg.Days, i)
				}
			}
		}
		sort.Ints(sg.Days)
		mac := strings.ToUpper(m)
		out[mac] = append(out[mac], sg)
	}
	return out, nil
}

var owDays = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func (o *openwrt) SetSchedule(ctx context.Context, mac string, ws []SchedWindow) error {
	rs, err := o.rules(ctx)
	if err != nil {
		return err
	}
	prefix := owSched + strings.ReplaceAll(mac, ":", "") + "-"
	changed := false
	for sec, v := range rs {
		if n, _ := v["name"].(string); strings.HasPrefix(n, prefix) {
			if err := o.call(ctx, "uci", "delete", map[string]string{"config": "firewall", "section": sec}, nil); err != nil {
				return err
			}
			changed = true
		}
	}
	for i, sg := range splitSchedule(ws) {
		days := make([]string, len(sg.Days))
		for j, d := range sg.Days {
			days[j] = owDays[d]
		}
		vals := map[string]any{"name": fmt.Sprintf("%s%d", prefix, i+1), "src": "*", "dest": "wan", "src_mac": mac, "proto": "all", "target": "REJECT",
			"start_time": sg.Start, "stop_time": sg.Stop, "weekdays": strings.Join(days, " ")}
		if err := o.call(ctx, "uci", "add", map[string]any{"config": "firewall", "type": "rule", "values": vals}, nil); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return o.apply(ctx)
}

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
	vals := map[string]any{"name": owPrefix + strings.ReplaceAll(mac, ":", ""), "src": "*", "dest": "wan", "src_mac": mac, "proto": "all", "target": "REJECT"}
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
const mtSched = "umbral-horario"

func (m *mikrotik) Networks(ctx context.Context) ([]RouterNet, error) {
	var addrs []map[string]string
	if err := m.do(ctx, "GET", "/ip/address", nil, &addrs); err != nil {
		return nil, err
	}
	var vl []map[string]string
	_ = m.do(ctx, "GET", "/interface/vlan", nil, &vl)
	ids := map[string]int{}
	for _, v := range vl {
		var n int
		if _, err := fmt.Sscan(v["vlan-id"], &n); err == nil {
			ids[v["name"]] = n
		}
	}
	out := []RouterNet{}
	for _, a := range addrs {
		ip, n, err := net.ParseCIDR(a["address"])
		if err != nil || ip.To4() == nil || !ip.IsPrivate() || a["disabled"] == "true" || a["dynamic"] == "true" {
			continue
		}
		out = append(out, RouterNet{Name: a["interface"], VLAN: ids[a["interface"]], Subnet: n.String(), Up: a["invalid"] != "true"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *mikrotik) Scheduled(ctx context.Context) (map[string][]schedSeg, error) {
	fs, err := m.filters(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]schedSeg{}
	for _, f := range fs {
		if f["comment"] != mtSched || f["src-mac-address"] == "" {
			continue
		}
		parts := strings.Split(f["time"], ",")
		sg := schedSeg{Days: []int{}}
		if se := strings.SplitN(parts[0], "-", 2); len(se) == 2 {
			sg.Start, sg.Stop = rosClock(se[0]), rosClock(se[1])
		}
		for _, d := range parts[1:] {
			for i, x := range mtDays {
				if strings.TrimSpace(d) == x {
					sg.Days = append(sg.Days, i)
				}
			}
		}
		sort.Ints(sg.Days)
		mac := strings.ToUpper(f["src-mac-address"])
		out[mac] = append(out[mac], sg)
	}
	return out, nil
}

func rosClock(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, ":") {
		return s
	}
	t := parseROSDuration(s)
	return fmt.Sprintf("%02d:%02d:%02d", t/3600, t/60%60, t%60)
}

var mtDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func (m *mikrotik) SetSchedule(ctx context.Context, mac string, ws []SchedWindow) error {
	fs, err := m.filters(ctx)
	if err != nil {
		return err
	}
	for _, f := range fs {
		if f["comment"] == mtSched && strings.EqualFold(f["src-mac-address"], mac) {
			if err := m.do(ctx, "DELETE", "/ip/firewall/filter/"+url.PathEscape(f[".id"]), nil, nil); err != nil {
				return err
			}
		}
	}
	segs := splitSchedule(ws)
	if len(segs) == 0 {
		return nil
	}
	if fs, err = m.filters(ctx); err != nil {
		return err
	}
	first := ""
	for _, f := range fs {
		if f["chain"] == "forward" && f[".id"] != "" {
			first = f[".id"]
			break
		}
	}
	for _, sg := range segs {
		days := make([]string, len(sg.Days))
		for j, d := range sg.Days {
			days[j] = mtDays[d]
		}
		rule := map[string]string{"chain": "forward", "src-mac-address": mac, "action": "drop", "comment": mtSched,
			"time": sg.Start + "-" + sg.Stop + "," + strings.Join(days, ",")}
		if first != "" {
			rule["place-before"] = first
		}
		if err := m.do(ctx, "PUT", "/ip/firewall/filter", rule, nil); err != nil {
			return err
		}
	}
	return nil
}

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
	var id, clk map[string]string
	_ = m.do(ctx, "GET", "/system/identity", nil, &id)
	ri := RouterInfo{Model: r["board-name"], Firmware: "RouterOS " + r["version"], Uptime: parseROSDuration(r["uptime"]), Hostname: id["name"]}
	if m.do(ctx, "GET", "/system/clock", nil, &clk) == nil && len(clk["time"]) >= 5 {
		ri.Clock = clk["time"][:5]
	}
	return ri, nil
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
				sig = c["signal-strength"]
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
