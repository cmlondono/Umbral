package core

import (
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestLoginLockPerUserAndParallel(t *testing.T) {
	a, err := NewAuth(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetPassword("ana", "una-clave-larga"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxFails; i++ {
		_, _, _, err = a.Login("10.0.0."+string(rune('1'+i)), "ana", "mala", "", false)
	}
	if err != ErrLocked {
		t.Fatalf("cambiando de IP debería bloquear al usuario: %v", err)
	}
	if _, _, _, err := a.Login("10.0.9.9", "ana", "una-clave-larga", "", false); err != ErrLocked {
		t.Fatalf("usuario bloqueado entró desde otra IP: %v", err)
	}

	b, _ := NewAuth(t.TempDir())
	_ = b.SetPassword("eva", "una-clave-larga")
	var mu sync.Mutex
	var wg sync.WaitGroup
	tried := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _, err := b.Login("10.1.1.1", "eva", "mala", "", false)
			if err != ErrLocked {
				mu.Lock()
				tried++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if tried >= maxFails {
		t.Fatalf("en paralelo se probaron %d contraseñas sin bloqueo", tried)
	}
}

func TestSafeDataRoot(t *testing.T) {
	for _, ok := range []string{"/srv/umbral", "/mnt/datos", "/opt/umbral", "/srvx"} {
		if err := SafeDataRoot(ok); err != nil {
			t.Fatalf("%s rechazada: %v", ok, err)
		}
	}
	for _, bad := range []string{"/", "/etc", "/etc/cron.d", "/var/lib/docker", "/usr/local", "/root", "srv/umbral", "/srv/../etc"} {
		if SafeDataRoot(bad) == nil {
			t.Fatalf("%s aceptada", bad)
		}
	}
}

func TestSafeBindOutsideRoot(t *testing.T) {
	root := t.TempDir()
	in := filepath.Join(root, "app", "data")
	_ = os.MkdirAll(in, 0o755)
	if err := safeBindDirs(root, in); err != nil {
		t.Fatalf("dentro de la carpeta: %v", err)
	}
	out := t.TempDir()
	link := filepath.Join(root, "app", "fuera")
	if err := os.Symlink(out, link); err != nil {
		t.Skip("sin enlaces simbólicos en este sistema")
	}
	if safeBindDirs(root, link) == nil {
		t.Fatal("un enlace que sale de la carpeta de datos se aceptó")
	}
}

func TestAllowNets(t *testing.T) {
	nets, lan, err := parseAllowNets([]string{"192.168.1.0/24", "lan", "100.64.0.0/10"})
	if err != nil || !lan || len(nets) != 2 {
		t.Fatalf("nets = %v, lan = %v, %v", nets, lan, err)
	}
	if _, _, err := parseAllowNets([]string{"192.168.1.0"}); err == nil {
		t.Fatal("red sin máscara aceptada")
	}
	if !netsAllow(nets, false, net.ParseIP("127.0.0.1")) || !netsAllow(nets, false, net.ParseIP("192.168.1.30")) || netsAllow(nets, false, net.ParseIP("192.168.20.5")) {
		t.Fatal("netsAllow")
	}
	cs, err := LoadConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cs.SetAllowNets([]string{"100.64.0.0/10"}, net.ParseIP("192.168.1.30")) == nil {
		t.Fatal("aceptó una lista que deja fuera a quien la guarda")
	}
	if err := cs.SetAllowNets([]string{"192.168.1.0/24", "100.64.0.0/10"}, net.ParseIP("192.168.1.30")); err != nil {
		t.Fatal(err)
	}
	if cs.Allowed(net.ParseIP("192.168.20.5")) || !cs.Allowed(net.ParseIP("100.100.1.1")) {
		t.Fatal("la lista guardada no se aplica")
	}
	var f dockerNetFilter
	_, d, _ := net.ParseCIDR("172.18.0.0/16")
	f.set([]*net.IPNet{d})
	if !f.contains(net.ParseIP("172.18.0.5")) || f.contains(net.ParseIP("127.0.0.1")) || f.contains(net.ParseIP("192.168.1.30")) {
		t.Fatal("filtro de redes de Docker")
	}
}

func TestConfigKeepsUnchangedDataRoot(t *testing.T) {
	cs, err := LoadConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cs.cfg.DataRoot = "/var/lib/antigua"
	p := cs.Public()
	p.ServerName = "otro"
	if err := cs.Update(p); err != nil {
		t.Fatalf("guardar otros ajustes con la carpeta de siempre: %v", err)
	}
	p.DataRoot = "/etc/umbral"
	if cs.Update(p) == nil {
		t.Fatal("aceptó una carpeta del sistema")
	}
}

func TestReadRequestFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "req")
	_ = os.WriteFile(p, []byte(`{"id":"x"}`), 0o600)
	if b, err := readRequestFile(p, 4096); err != nil || string(b) != `{"id":"x"}` {
		t.Fatalf("%q, %v", b, err)
	}
	if _, err := readRequestFile(p, 4); err == nil {
		t.Fatal("aceptó una petición demasiado grande")
	}
}
