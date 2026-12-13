package std

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// HttpScope controls which hosts and IP addresses a run's HTTP client may reach.
type HttpScope struct {
	scoped         bool
	allowedHosts   []string
	denyPrivateIPs bool
}

// AllowHost returns a copy of the scope with host (name or "*.domain") added to the allowlist.
func (s HttpScope) AllowHost(host string) HttpScope {
	// Normalize host and append if unique.
	if !s.scoped {
		return s
	}
	norm := normalizeHost(host)
	hosts := append([]string(nil), s.allowedHosts...)
	if norm != "" && !slices.Contains(hosts, norm) {
		hosts = append(hosts, norm)
	}
	s.allowedHosts = hosts
	return s
}

// AllowHosts returns a copy of the scope with all given hosts added to the allowlist.
func (s HttpScope) AllowHosts(hosts ...string) HttpScope {
	for _, h := range hosts {
		s = s.AllowHost(h)
	}
	return s
}

// DenyPrivateIPs returns a copy of the scope with private/reserved IP blocking set to deny.
func (s HttpScope) DenyPrivateIPs(deny bool) HttpScope {
	if s.scoped {
		s.denyPrivateIPs = deny
	}
	return s
}

// IsRestricted reports whether this HTTP scope enforces host or IP restrictions.
func (s HttpScope) IsRestricted() bool {
	return s.scoped
}

// CheckHost validates a requested host name or literal IP against the scope.
func (s HttpScope) CheckHost(host string) error {
	// Check non-empty host, allowlist match, and literal IP restrictions.
	if !s.scoped {
		return nil
	}
	norm := normalizeHost(host)
	if norm == "" {
		return errors.New("a request to no host is not allowed")
	}
	if len(s.allowedHosts) > 0 {
		matched := false
		for _, allowed := range s.allowedHosts {
			if hostIsAllowed(allowed, norm) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: not one of the run's allowed hosts", norm)
		}
	}
	if addr, err := netip.ParseAddr(norm); err == nil {
		return s.CheckIP(addr)
	}
	return nil
}

// CheckIP validates a resolved or literal IP address against private/reserved ranges.
func (s HttpScope) CheckIP(ip netip.Addr) error {
	// Permit all IPs unless scoped with denyPrivateIPs enabled.
	if !s.scoped || !s.denyPrivateIPs {
		return nil
	}
	blocked := false
	if ip.Is4() {
		blocked = isPrivateV4(ip.As4())
	} else if ip.Is6() {
		blocked = isPrivateV6(ip)
	}
	if blocked {
		return fmt.Errorf("%s: a private or reserved address, which this run may not reach", ip.String())
	}
	return nil
}
