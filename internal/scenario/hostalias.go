package scenario

import "strings"

// localHosts are the loopback spellings rewritten by RewriteLocalhost.
var localHosts = []string{"localhost", "127.0.0.1", "[::1]"}

// rewriteHost replaces a loopback host right after "scheme://" with alias.
func rewriteHost(u, alias string) string {
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok {
		return u
	}
	for _, h := range localHosts {
		if rest == h || strings.HasPrefix(rest, h+":") || strings.HasPrefix(rest, h+"/") {
			return scheme + "://" + alias + rest[len(h):]
		}
	}
	return u
}

// RewriteLocalhost points every loopback URL of the target (OCPP endpoint,
// provisioning, commands, matrix targets) at alias. It is used when evtest
// runs in a container, where localhost is the container itself, so that a
// CPMS running on the host stays reachable (alias host.docker.internal).
// It returns the number of rewritten URLs.
func (d *Definition) RewriteLocalhost(alias string) int {
	n := 0
	rw := func(u *string) {
		if r := rewriteHost(*u, alias); r != *u {
			*u = r
			n++
		}
	}
	rw(&d.Target.URL)
	for i := range d.Target.Provision {
		rw(&d.Target.Provision[i].URL)
	}
	for name, c := range d.Target.Commands {
		rw(&c.URL)
		d.Target.Commands[name] = c
	}
	if d.Matrix != nil {
		for i := range d.Matrix.Targets {
			rw(&d.Matrix.Targets[i].URL)
		}
	}
	return n
}
