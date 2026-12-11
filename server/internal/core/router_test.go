package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// testServer levanta un servidor HTTP de verdad en 127.0.0.1 para las pruebas.
type testServer struct {
	URL string
	l   net.Listener
}

func newTestServer(h http.Handler) *testServer {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() { _ = http.Serve(l, h) }()
	return &testServer{URL: "http://" + l.Addr().String(), l: l}
}

func (s *testServer) Close()               { _ = s.l.Close() }
func (s *testServer) Client() *http.Client { return &http.Client{} }

func fakeOpenWrt(t *testing.T) (*testServer, *map[string]map[string]any) {
	var mu sync.Mutex
	rules := map[string]map[string]any{"cfg01": {"name": "Allow-Ping", "src": "wan"}}
	n := 0
	srv := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ubus" {
			http.NotFound(w, r)
			return
		}
		var req struct{ Params []json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&req)
		var sid, obj, method string
		_ = json.Unmarshal(req.Params[0], &sid)
		_ = json.Unmarshal(req.Params[1], &obj)
		_ = json.Unmarshal(req.Params[2], &method)
		reply := func(res ...any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": res})
		}
		if obj == "session" && method == "login" {
			var a map[string]string
			_ = json.Unmarshal(req.Params[3], &a)
			if a["password"] != "secreta" || (a["username"] != "root" && a["username"] != "lector") {
				reply(6)
				return
			}
			reply(0, map[string]string{"ubus_rpc_session": map[string]string{"root": "abc", "lector": "lec"}[a["username"]]})
			return
		}
		if sid != "abc" && sid != "lec" {
			reply(6)
			return
		}
		if obj == "session" && method == "access" {
			reply(0, map[string]bool{"access": sid == "abc"})
			return
		}
		reads := map[string]bool{"luci-rpc.getDHCPLeases": true, "luci-rpc.getHostHints": true, "iwinfo.devices": true, "iwinfo.info": true, "iwinfo.assoclist": true}
		if sid == "lec" && !reads[obj+"."+method] {
			reply(6)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch obj + "." + method {
		case "system.board":
			reply(0, map[string]any{"model": "GL.iNet GL-MT6000", "hostname": "OpenWrt", "release": map[string]string{"description": "OpenWrt 24.10.0"}})
		case "system.info":
			reply(0, map[string]any{"uptime": 3600})
		case "luci-rpc.getDHCPLeases":
			reply(0, map[string]any{"dhcp_leases": []map[string]string{{"hostname": "portatil", "macaddr": "aa:bb:cc:dd:ee:01", "ipaddr": "192.168.1.50"}}})
		case "luci-rpc.getHostHints":
			reply(0, map[string]any{
				"AA:BB:CC:DD:EE:01": map[string]any{"name": "otro-nombre", "ipaddrs": []string{"192.168.1.50"}},
				"AA:BB:CC:DD:EE:09": map[string]any{"name": "impresora", "ipaddrs": []string{"192.168.1.9"}},
			})
		case "iwinfo.devices":
			reply(0, map[string]any{"devices": []string{"phy0-ap0", "phy1-ap0", "phy1-sta0"}})
		case "iwinfo.info":
			var a map[string]string
			_ = json.Unmarshal(req.Params[3], &a)
			reply(0, map[string]map[string]any{"phy0-ap0": {"mode": "Master", "frequency": 2437}, "phy1-ap0": {"mode": "Master", "frequency": 5180}, "phy1-sta0": {"mode": "Client", "frequency": 5180}}[a["device"]])
		case "iwinfo.assoclist":
			var a map[string]string
			_ = json.Unmarshal(req.Params[3], &a)
			reply(0, map[string]any{"results": map[string][]map[string]any{
				"phy0-ap0":  {{"mac": "aa:bb:cc:dd:ee:02", "signal": -61}},
				"phy1-ap0":  {{"mac": "AA:BB:CC:DD:EE:01", "signal": -48}},
				"phy1-sta0": {{"mac": "11:22:33:44:55:66", "signal": -70}},
			}[a["device"]]})
		case "network.interface.dump":
			reply(0, map[string]any{"interface": []map[string]any{
				{"interface": "loopback", "up": true, "l3_device": "lo", "ipv4-address": []map[string]any{{"address": "127.0.0.1", "mask": 8}}},
				{"interface": "lan", "up": true, "l3_device": "br-lan", "ipv4-address": []map[string]any{{"address": "192.168.1.1", "mask": 24}}},
				{"interface": "iot", "up": true, "l3_device": "br-lan.20", "ipv4-address": []map[string]any{{"address": "192.168.20.1", "mask": 24}}},
				{"interface": "wan", "up": true, "l3_device": "eth1", "ipv4-address": []map[string]any{{"address": "10.0.0.2", "mask": 24}}, "route": []map[string]any{{"target": "0.0.0.0", "mask": 0}}},
			}})
		case "uci.get":
			reply(0, map[string]any{"values": rules})
		case "uci.add":
			var a struct{ Values map[string]any }
			_ = json.Unmarshal(req.Params[3], &a)
			n++
			rules[fmt.Sprintf("cfgx%d", n)] = a.Values
			reply(0, map[string]string{"section": "cfgx"})
		case "uci.delete":
			var a map[string]string
			_ = json.Unmarshal(req.Params[3], &a)
			delete(rules, a["section"])
			reply(0)
		case "uci.commit", "luci.setInitAction", "system.reboot":
			reply(0)
		default:
			reply(4)
		}
	}))
	return srv, &rules
}

func TestOpenWrtDriver(t *testing.T) {
	srv, rules := fakeOpenWrt(t)
	defer srv.Close()
	ctx := context.Background()
	bad := &openwrt{base: srv.URL, user: "root", pass: "mala", hc: srv.Client()}
	if _, err := bad.Info(ctx); err == nil || !strings.Contains(err.Error(), "incorrectos") {
		t.Fatalf("contraseña mala: %v", err)
	}
	o := &openwrt{base: srv.URL, user: "root", pass: "secreta", hc: srv.Client()}
	info, err := o.Info(ctx)
	if err != nil || info.Model != "GL.iNet GL-MT6000" || info.Uptime != 3600 {
		t.Fatalf("info = %+v, %v", info, err)
	}
	ls, err := o.Leases(ctx)
	if err != nil || len(ls) != 2 || ls[0].MAC != "AA:BB:CC:DD:EE:01" || ls[0].Name != "portatil" || ls[1].Name != "impresora" || ls[1].IP != "192.168.1.9" {
		t.Fatalf("leases = %+v, %v", ls, err)
	}
	if c := o.Caps(ctx); !c.Block || !c.Reboot {
		t.Fatalf("root debería poder todo: %+v", c)
	}
	if err := o.Block(ctx, "AA:BB:CC:DD:EE:01"); err != nil {
		t.Fatal(err)
	}
	_ = o.Block(ctx, "AA:BB:CC:DD:EE:01") // no duplica
	if b, _ := o.Blocked(ctx); len(b) != 1 || b[0] != "AA:BB:CC:DD:EE:01" || len(*rules) != 2 {
		t.Fatalf("bloqueados = %v, reglas = %v", b, *rules)
	}
	if err := o.Unblock(ctx, "aa:bb:cc:dd:ee:01"); err != nil {
		t.Fatal(err)
	}
	if b, _ := o.Blocked(ctx); len(b) != 0 || len(*rules) != 1 {
		t.Fatalf("tras desbloquear = %v", b)
	}
}

func TestOpenWrtReadOnly(t *testing.T) {
	srv, _ := fakeOpenWrt(t)
	defer srv.Close()
	ctx := context.Background()
	o := &openwrt{base: srv.URL, user: "lector", pass: "secreta", hc: srv.Client()}
	if info, err := o.Info(ctx); err != nil || info.Model != "" {
		t.Fatalf("info = %+v, %v", info, err)
	}
	if ls, err := o.Leases(ctx); err != nil || len(ls) != 2 {
		t.Fatalf("leases = %+v, %v", ls, err)
	}
	ws, err := o.Wifi(ctx)
	if err != nil || len(ws) != 2 {
		t.Fatalf("wifi = %+v, %v", ws, err)
	}
	if ws[0].MAC != "AA:BB:CC:DD:EE:02" || ws[0].Band != "2,4 GHz" || ws[0].Signal == nil || *ws[0].Signal != -61 || ws[1].Band != "5 GHz" {
		t.Fatalf("wifi = %+v", ws)
	}
	if c := o.Caps(ctx); c.Block || c.Reboot {
		t.Fatalf("solo lectura: %+v", c)
	}

	r := &Router{sec: routerSecret{Password: "secreta"}, st: RouterState{Blocked: []string{}}}
	cfg := RouterConfig{Kind: "openwrt", URL: srv.URL, User: "lector"}
	r.Refresh(cfg)
	st := r.State()
	if !st.Connected || st.Leases != 2 || !st.Wifi || st.WifiClients != 2 || st.Caps.Block {
		t.Fatalf("estado = %+v", st)
	}
	if d := r.Data(); d.Names["AA:BB:CC:DD:EE:09"] != "impresora" || d.Wifi["AA:BB:CC:DD:EE:01"].Band != "5 GHz" {
		t.Fatalf("datos = %+v", d)
	}
	if err := r.Do(cfg, "block", "AA:BB:CC:DD:EE:01"); err == nil || !strings.Contains(err.Error(), "permiso") {
		t.Fatalf("bloquear sin permiso: %v", err)
	}
	if tr, err := r.Test(cfg, nil); err != nil || tr.Leases != 2 || tr.Wifi != 2 || tr.Caps.Reboot {
		t.Fatalf("prueba = %+v, %v", tr, err)
	}
}

func TestProbeRouter(t *testing.T) {
	ow, _ := fakeOpenWrt(t)
	defer ow.Close()
	if k := probeRouter(ow.Client(), ow.URL); k != "openwrt" {
		t.Fatalf("OpenWrt detectado como %q", k)
	}
	mt := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/rest/") {
			w.Header().Set("WWW-Authenticate", `Basic realm="hAP"`)
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(200)
	}))
	defer mt.Close()
	if k := probeRouter(mt.Client(), mt.URL); k != "mikrotik" {
		t.Fatalf("MikroTik detectado como %q", k)
	}
	other := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer other.Close()
	if k := probeRouter(other.Client(), other.URL); k != "" {
		t.Fatalf("router sin API detectado como %q", k)
	}
	if d := DetectRouter(""); d.Kind != "" {
		t.Fatalf("sin puerta de enlace = %+v", d)
	}
}

func TestScannerRouterWifi(t *testing.T) {
	dir := t.TempDir()
	s := NewScanner(dir+"/red.json", dir)
	old := time.Now().Add(-time.Hour)
	s.known["AA:00:00:00:00:01"] = &NetDevice{MAC: "AA:00:00:00:00:01", IP: "192.168.1.20", FirstSeen: old, LastSeen: old}
	s.state.Subnet = "192.168.1.0/24"
	s.arp = map[string]bool{}
	sig := -55
	s.SetRouter(Config{}, RouterData{
		Names: map[string]string{"AA:00:00:00:00:02": "movil"},
		IPs:   map[string]string{"AA:00:00:00:00:01": "192.168.1.20", "AA:00:00:00:00:02": "192.168.1.30", "AA:00:00:00:00:03": "192.168.2.40"},
		Wifi: map[string]WifiClient{
			"AA:00:00:00:00:01": {MAC: "AA:00:00:00:00:01", Band: "5 GHz", Signal: &sig},
			"AA:00:00:00:00:02": {MAC: "AA:00:00:00:00:02", Band: "2,4 GHz"},
			"AA:00:00:00:00:03": {MAC: "AA:00:00:00:00:03"},
			"AA:00:00:00:00:04": {MAC: "AA:00:00:00:00:04"},
		},
	})
	devs := s.State().Devices
	if len(devs) != 2 {
		t.Fatalf("dispositivos = %+v", devs)
	}
	by := map[string]NetDevice{}
	for _, d := range devs {
		by[d.MAC] = d
	}
	a, b := by["AA:00:00:00:00:01"], by["AA:00:00:00:00:02"]
	if !a.Online || a.Link != "wifi" || a.Band != "5 GHz" || a.Signal == nil || *a.Signal != -55 {
		t.Fatalf("conocido por Wi-Fi = %+v", a)
	}
	if !b.Online || b.Name != "movil" || b.IP != "192.168.1.30" || b.Link != "wifi" {
		t.Fatalf("nuevo por Wi-Fi = %+v", b)
	}
	s.SetRouter(Config{}, RouterData{})
	for _, d := range s.State().Devices {
		if d.Online || d.Link != "" {
			t.Fatalf("tras salir del Wi-Fi = %+v", d)
		}
	}
}

func TestSplitSchedule(t *testing.T) {
	got := splitSchedule([]SchedWindow{{Start: "22:00", Stop: "07:00", Days: []int{5, 0}}})
	want := []schedSeg{{"22:00:00", "23:59:59", []int{0, 5}}, {"00:00:00", "07:00:00", []int{1, 6}}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("partido = %v", got)
	}
	if got := splitSchedule([]SchedWindow{{Start: "23:00", Stop: "00:00", Days: []int{1}}}); len(got) != 1 {
		t.Fatalf("hasta las 00:00 = %v", got)
	}
	for _, bad := range [][]SchedWindow{{{Start: "7:00", Stop: "08:00", Days: []int{1}}}, {{Start: "08:00", Stop: "08:00", Days: []int{1}}}, {{Start: "08:00", Stop: "09:00"}}, {{Start: "08:00", Stop: "09:00", Days: []int{7}}}} {
		if ValidSchedule(bad) == nil {
			t.Fatalf("horario no válido aceptado: %+v", bad)
		}
	}
	if SchedText([]SchedWindow{{Start: "22:00", Stop: "07:00", Days: []int{0, 1, 5}}}) != "22:00–07:00 L V D" {
		t.Fatalf("texto = %q", SchedText([]SchedWindow{{Start: "22:00", Stop: "07:00", Days: []int{0, 1, 5}}}))
	}
	if rosClock("22h") != "22:00:00" || rosClock("23h59m59s") != "23:59:59" || rosClock("0s") != "00:00:00" || rosClock("07:00:00") != "07:00:00" {
		t.Fatal("rosClock")
	}
}

func TestOpenWrtNetworksAndSchedule(t *testing.T) {
	srv, rules := fakeOpenWrt(t)
	defer srv.Close()
	ctx := context.Background()
	o := &openwrt{base: srv.URL, user: "root", pass: "secreta", hc: srv.Client()}
	ns, err := o.Networks(ctx)
	if err != nil || len(ns) != 2 || ns[0].Name != "iot" || ns[0].VLAN != 20 || ns[0].Subnet != "192.168.20.0/24" || ns[1].Name != "lan" || ns[1].VLAN != 0 {
		t.Fatalf("redes = %+v, %v", ns, err)
	}

	r := newRouter(t.TempDir())
	r.sec.Password = "secreta"
	cfg := RouterConfig{Kind: "openwrt", URL: srv.URL, User: "root"}
	ws := []SchedWindow{{Start: "22:00", Stop: "07:00", Days: []int{1, 2, 3, 4, 5}}}
	if err := r.SetSchedule(cfg, "aa:bb:cc:dd:ee:01", ws); err != nil {
		t.Fatal(err)
	}
	st := r.State()
	if !st.SchedRead || len(st.SchedApplied) != 1 || st.SchedApplied[0] != "AA:BB:CC:DD:EE:01" || len(st.SchedDiffer) != 0 {
		t.Fatalf("tras guardar = %+v", st)
	}
	count := 0
	for _, v := range *rules {
		if n, _ := v["name"].(string); strings.HasPrefix(n, owSched) {
			count++
			if v["src"] != "*" || v["dest"] != "wan" || v["target"] != "REJECT" {
				t.Fatalf("regla = %v", v)
			}
		}
	}
	if count != 2 {
		t.Fatalf("reglas de horario = %d", count)
	}
	for _, v := range *rules {
		if v["stop_time"] == "07:00:00" {
			v["stop_time"] = "08:00:00"
		}
	}
	r.Refresh(cfg)
	if st := r.State(); len(st.SchedApplied) != 0 || len(st.SchedDiffer) != 1 {
		t.Fatalf("regla cambiada = %+v", st)
	}
	(*rules)["ajena"] = map[string]any{"name": owSched + "AABBCCDDEE05-1", "src_mac": "AA:BB:CC:DD:EE:05", "start_time": "10:00:00", "stop_time": "11:00:00", "weekdays": "Mon"}
	r.Refresh(cfg)
	if st := r.State(); len(st.SchedDiffer) != 2 {
		t.Fatalf("regla ajena = %+v", st)
	}
	if err := r.SetSchedule(cfg, "AA:BB:CC:DD:EE:01", nil); err != nil {
		t.Fatal(err)
	}
	if st := r.State(); len(st.Schedules) != 0 || len(st.SchedDiffer) != 1 || st.SchedDiffer[0] != "AA:BB:CC:DD:EE:05" {
		t.Fatalf("tras quitar = %+v", st)
	}
	ro := newRouter(t.TempDir())
	ro.sec.Password = "secreta"
	if err := ro.SetSchedule(RouterConfig{Kind: "openwrt", URL: srv.URL, User: "lector"}, "AA:BB:CC:DD:EE:01", ws); err == nil || !strings.Contains(err.Error(), "permiso") {
		t.Fatalf("solo lectura: %v", err)
	}
}

func TestScannerRouterVLANs(t *testing.T) {
	dir := t.TempDir()
	s := NewScanner(dir+"/red.json", dir)
	s.state.Subnet = "192.168.1.0/24"
	s.arp = map[string]bool{"AA:00:00:00:00:01": true}
	now := time.Now()
	s.known["AA:00:00:00:00:01"] = &NetDevice{MAC: "AA:00:00:00:00:01", IP: "192.168.1.20", FirstSeen: now, LastSeen: now}
	s.SetRouter(Config{}, RouterData{
		Nets:   []RouterNet{{Name: "iot", VLAN: 20, Subnet: "192.168.20.0/24"}, {Name: "lan", Subnet: "192.168.1.0/24"}},
		IPs:    map[string]string{"AA:00:00:00:00:01": "192.168.1.20", "AA:00:00:00:00:02": "192.168.20.31", "AA:00:00:00:00:03": "192.168.20.40", "AA:00:00:00:00:04": "192.168.1.50", "AA:00:00:00:00:05": "172.16.0.9"},
		Leased: map[string]bool{"AA:00:00:00:00:02": true, "AA:00:00:00:00:03": true, "AA:00:00:00:00:04": true, "AA:00:00:00:00:05": true},
		Wifi:   map[string]WifiClient{"AA:00:00:00:00:02": {MAC: "AA:00:00:00:00:02", Band: "2,4 GHz"}},
	})
	by := map[string]NetDevice{}
	for _, d := range s.State().Devices {
		by[d.MAC] = d
	}
	if len(by) != 3 {
		t.Fatalf("dispositivos = %+v", by)
	}
	if d := by["AA:00:00:00:00:01"]; !d.Online || d.Net != "lan" || d.Unverified {
		t.Fatalf("01 = %+v", d)
	}
	if d := by["AA:00:00:00:00:02"]; !d.Online || d.Net != "iot" || d.Link != "wifi" || d.Unverified {
		t.Fatalf("02 = %+v", d)
	}
	if d := by["AA:00:00:00:00:03"]; d.Online || d.Net != "iot" || !d.Unverified {
		t.Fatalf("03 = %+v", d)
	}
}

// Simulador de la API REST de RouterOS 7.
func TestMikrotikDriver(t *testing.T) {
	var mu sync.Mutex
	filters := []map[string]string{{".id": "*1", "chain": "forward", "action": "fasttrack-connection"}}
	next := 2
	srv := newTestServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		if u != "admin" || p != "secreta" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /rest/system/resource":
			_ = json.NewEncoder(w).Encode(map[string]string{"board-name": "hAP ax2", "version": "7.16.1 (stable)", "uptime": "1d2h3m4s"})
		case "GET /rest/system/identity":
			_ = json.NewEncoder(w).Encode(map[string]string{"name": "MikroTik"})
		case "GET /rest/ip/dhcp-server/lease":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"mac-address": "AA:BB:CC:DD:EE:02", "address": "192.168.88.20", "host-name": "tele"}})
		case "GET /rest/interface/wireless/registration-table":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"mac-address": "AA:BB:CC:DD:EE:03", "signal-strength": "-61@6Mbps"}})
		case "GET /rest/user":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "admin", "group": "lectura"}})
		case "GET /rest/user/group":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "lectura", "policy": "read,api,rest-api,!write,!reboot"}})
		case "GET /rest/ip/firewall/filter":
			_ = json.NewEncoder(w).Encode(filters)
		case "PUT /rest/ip/firewall/filter":
			var f map[string]string
			_ = json.NewDecoder(r.Body).Decode(&f)
			if f["place-before"] != "*1" {
				t.Errorf("la regla debería ir la primera: %v", f)
			}
			delete(f, "place-before")
			f[".id"] = "*" + string(rune('0'+next))
			next++
			filters = append([]map[string]string{f}, filters...)
			_ = json.NewEncoder(w).Encode(f)
		case "DELETE /rest/ip/firewall/filter/*2":
			filters = filters[1:]
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	m := &mikrotik{base: srv.URL, user: "admin", pass: "secreta", hc: srv.Client()}
	info, err := m.Info(ctx)
	if err != nil || info.Model != "hAP ax2" || info.Uptime != 93784 || info.Hostname != "MikroTik" {
		t.Fatalf("info = %+v, %v", info, err)
	}
	if ls, _ := m.Leases(ctx); len(ls) != 1 || ls[0].Name != "tele" {
		t.Fatalf("leases = %+v", ls)
	}
	if ws, err := m.Wifi(ctx); err != nil || len(ws) != 1 || ws[0].Signal == nil || *ws[0].Signal != -61 {
		t.Fatalf("wifi = %+v, %v", ws, err)
	}
	if c := m.Caps(ctx); c.Block || c.Reboot {
		t.Fatalf("grupo de solo lectura: %+v", c)
	}
	if err := m.Block(ctx, "AA:BB:CC:DD:EE:02"); err != nil {
		t.Fatal(err)
	}
	if b, _ := m.Blocked(ctx); len(b) != 1 {
		t.Fatalf("bloqueados = %v", b)
	}
	if err := m.Unblock(ctx, "AA:BB:CC:DD:EE:02"); err != nil {
		t.Fatal(err)
	}
	if b, _ := m.Blocked(ctx); len(b) != 0 {
		t.Fatalf("tras desbloquear = %v", b)
	}
	bad := &mikrotik{base: srv.URL, user: "admin", pass: "x", hc: srv.Client()}
	if _, err := bad.Info(ctx); err == nil || !strings.Contains(err.Error(), "incorrectos") {
		t.Fatalf("contraseña mala: %v", err)
	}
}

func TestParseServeStatus(t *testing.T) {
	b := []byte(`{"TCP":{"443":{"HTTPS":true},"8080":{"HTTPS":true}},"Web":{"srv.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8420"}}},"srv.tail1234.ts.net:8080":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8080"}}}}}`)
	l := parseServeStatus(b)
	if len(l) != 2 || l[0].Port != 443 || l[0].URL != "https://srv.tail1234.ts.net" || l[0].Local != 8420 || l[1].URL != "https://srv.tail1234.ts.net:8080" || l[1].Local != 8080 {
		t.Fatalf("serve = %+v", l)
	}
	if l := parseServeStatus([]byte(`{}`)); len(l) != 0 {
		t.Fatalf("vacío = %+v", l)
	}
}

func TestClientIPBehindProxy(t *testing.T) {
	r, _ := http.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 100.88.1.2")
	if ip := clientIP(r).String(); ip != "100.88.1.2" {
		t.Fatalf("detrás del proxy = %s", ip)
	}
	r.RemoteAddr = "192.168.1.30:5555"
	if ip := clientIP(r).String(); ip != "192.168.1.30" {
		t.Fatalf("sin proxy, la cabecera no cuenta: %s", ip)
	}
}

func TestValidRouter(t *testing.T) {
	if ValidRouter(RouterConfig{}) != nil || ValidRouter(RouterConfig{Kind: "openwrt", URL: "https://192.168.1.1", User: "root"}) != nil {
		t.Fatal("configuraciones válidas rechazadas")
	}
	if ValidRouter(RouterConfig{Kind: "tplink", URL: "https://x", User: "a"}) == nil || ValidRouter(RouterConfig{Kind: "openwrt", URL: "192.168.1.1", User: "root"}) == nil {
		t.Fatal("configuraciones no válidas aceptadas")
	}
}
