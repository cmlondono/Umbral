package core

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const lanNetToken = "lan"

var lanCache struct {
	sync.Mutex
	n  *net.IPNet
	at time.Time
}

func serverLAN() *net.IPNet {
	lanCache.Lock()
	defer lanCache.Unlock()
	if time.Since(lanCache.at) < time.Minute {
		return lanCache.n
	}
	lanCache.n, lanCache.at = nil, time.Now()
	if iface, _ := defaultRoute(); iface != "" {
		if n, err := ifaceIPv4(iface); err == nil {
			lanCache.n = &net.IPNet{IP: n.IP.Mask(n.Mask), Mask: n.Mask}
		}
	}
	return lanCache.n
}

func parseAllowNets(list []string) (nets []*net.IPNet, lan bool, err error) {
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == lanNetToken {
			lan = true
			continue
		}
		_, n, e := net.ParseCIDR(s)
		if e != nil {
			return nil, false, errors.New("Red no válida: " + s + ". Usa el formato 192.168.1.0/24 o «lan».")
		}
		nets = append(nets, n)
	}
	return nets, lan, nil
}

func netsAllow(nets []*net.IPNet, lan bool, ip net.IP) bool {
	if ip.IsLoopback() {
		return true
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	if lan {
		if n := serverLAN(); n != nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

func (cs *ConfigStore) SetAllowNets(list []string, from net.IP) error {
	clean := []string{}
	seen := map[string]bool{}
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			clean = append(clean, s)
		}
	}
	nets, lan, err := parseAllowNets(clean)
	if err != nil {
		return err
	}
	if len(clean) == 0 {
		return errors.New("Deja al menos una red con acceso.")
	}
	if from != nil && !netsAllow(nets, lan, from) {
		return errors.New("Con esa lista perderías el acceso desde donde estás ahora (" + from.String() + "). Añade tu red antes de guardar.")
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.cfg.AllowNets = clean
	cs.nets, cs.lan = nets, lan
	return cs.save()
}

type dockerNetFilter struct {
	mu   sync.RWMutex
	nets []*net.IPNet
}

func (f *dockerNetFilter) set(n []*net.IPNet) {
	f.mu.Lock()
	f.nets = n
	f.mu.Unlock()
}

func (f *dockerNetFilter) contains(ip net.IP) bool {
	if ip.IsLoopback() {
		return false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, n := range f.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (d *Docker) Subnets(ctx context.Context) ([]*net.IPNet, error) {
	var ns []struct {
		IPAM struct {
			Config []struct {
				Subnet string `json:"Subnet"`
			} `json:"Config"`
		} `json:"IPAM"`
	}
	if err := d.do(ctx, "GET", "/networks", nil, &ns); err != nil {
		return nil, err
	}
	var out []*net.IPNet
	for _, n := range ns {
		for _, c := range n.IPAM.Config {
			if _, x, err := net.ParseCIDR(c.Subnet); err == nil {
				out = append(out, x)
			}
		}
	}
	return out, nil
}

var systemDirs = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/proc", "/root", "/run", "/sbin", "/sys", "/tmp", "/usr", "/var"}

func underDir(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}

func resolveExisting(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(p, rest)
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

func SafeDataRoot(p string) error {
	if !strings.HasPrefix(p, "/") {
		return errors.New("La carpeta de datos debe ser una ruta absoluta, como /srv/umbral.")
	}
	for _, c := range []string{path.Clean(p), path.Clean(filepath.ToSlash(resolveExisting(p)))} {
		if c == "/" {
			return errors.New("La carpeta de datos no puede ser la raíz del sistema.")
		}
		for _, d := range systemDirs {
			if underDir(c, d) {
				return errors.New("La carpeta de datos no puede estar dentro de " + d + ": es una carpeta del sistema. Usa, por ejemplo, /srv/umbral.")
			}
		}
	}
	return nil
}

func safeBind(root, p string) error {
	if err := SafeDataRoot(root); err != nil {
		return err
	}
	return safeBindDirs(root, p)
}

func safeBindDirs(root, p string) error {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	q, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	if !underDir(filepath.ToSlash(q), filepath.ToSlash(r)) {
		return errors.New(p + " apunta fuera de la carpeta de datos.")
	}
	return nil
}

func readRequestFile(p string, max int64) ([]byte, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|oNoFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("la petición no es válida")
	}
	return io.ReadAll(io.LimitReader(f, max))
}
