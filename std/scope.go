package std

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxSymlinkHops matches POSIX SYMLOOP_MAX for chained symlink traversal checks.
const maxSymlinkHops = 40

// FsScope controls which filesystem paths a run may reach.
type FsScope struct {
	restricted bool
	roots      []string
}

// UnrestrictedFs returns an FsScope allowing access to any path the process can reach.
func UnrestrictedFs() FsScope {
	return FsScope{}
}

// RootsFs returns an FsScope confined to the given directory roots, rejecting symlinks
// that escape those roots.
func RootsFs(roots ...string) FsScope {
	copied := make([]string, len(roots))
	copy(copied, roots)
	return FsScope{restricted: true, roots: copied}
}

// IsRestricted reports whether this scope restricts filesystem access.
func (s FsScope) IsRestricted() bool {
	return s.restricted
}

// MaskMode strips special permission bits outside 0o777 when the scope is restricted.
func (s FsScope) MaskMode(mode uint32) uint32 {
	if !s.restricted {
		return mode
	}
	return mode & 0o777
}

type fsReach uint8

const (
	reachRead fsReach = iota
	reachWrite
	reachStat
	reachRemove
	reachDir
)

// ResolveRead validates and resolves a path for reading.
func (s FsScope) ResolveRead(cwd, raw string) (string, error) {
	return s.resolve(reachRead, cwd, raw)
}

// ResolveWrite validates and resolves a path for writing or creating.
func (s FsScope) ResolveWrite(cwd, raw string) (string, error) {
	return s.resolve(reachWrite, cwd, raw)
}

// ResolveStat validates and resolves a path for stat/lstat.
func (s FsScope) ResolveStat(cwd, raw string) (string, error) {
	return s.resolve(reachStat, cwd, raw)
}

// ResolveRemove validates and resolves a path for removal (checking parent, not symlink target).
func (s FsScope) ResolveRemove(cwd, raw string) (string, error) {
	return s.resolve(reachRemove, cwd, raw)
}

// ResolveDir validates and resolves a path for directory listing or creation.
func (s FsScope) ResolveDir(cwd, raw string) (string, error) {
	return s.resolve(reachDir, cwd, raw)
}

func (s FsScope) resolve(reach fsReach, cwd, raw string) (string, error) {
	// Unrestricted scopes join relative to cwd without checks.
	if !s.restricted {
		if filepath.IsAbs(raw) {
			return raw, nil
		}
		return filepath.Join(cwd, raw), nil
	}
	if strings.IndexByte(raw, 0) >= 0 || len(s.roots) == 0 {
		return "", fsDenied(raw)
	}

	// Canonicalize configured roots loosely so non-existent roots still scope descendants.
	roots := make([]string, 0, len(s.roots))
	for _, root := range s.roots {
		if c, ok := CanonicalizeLoose(root); ok {
			roots = append(roots, c)
		}
	}
	if len(roots) == 0 {
		return "", fsDenied(raw)
	}

	// Compute normalized candidate path relative to absolute cwd.
	base := cwd
	if !filepath.IsAbs(base) {
		wd, err := os.Getwd()
		if err != nil {
			return "", fsDenied(raw)
		}
		base = filepath.Join(wd, base)
	}
	joined := raw
	if !filepath.IsAbs(joined) {
		joined = filepath.Join(base, raw)
	}
	candidate := NormalizePath(joined)

	// Removals check the parent directory and prevent deleting a root itself.
	if reach == reachRemove {
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return "", fsDenied(raw)
		}
		if _, err := verifyPath(parent, roots, raw); err != nil {
			return "", err
		}
		if target, ok := CanonicalizeLoose(candidate); ok && slices.Contains(roots, target) {
			return "", fsDenied(raw)
		}
		return candidate, nil
	}

	// Verify final destination after following all symlinks stays inside a root.
	resolved, err := verifyPath(candidate, roots, raw)
	if err != nil {
		return "", err
	}
	if reach == reachWrite && slices.Contains(roots, resolved) {
		return "", fsDenied(raw)
	}
	return candidate, nil
}

func fsDenied(raw string) error {
	return fmt.Errorf("%s: outside the run's file system scope: %w", raw, fs.ErrPermission)
}

func verifyPath(path string, roots []string, raw string) (string, error) {
	resolved, ok := resolveFollowingLinks(path, 0)
	if !ok || !underAny(roots, resolved) {
		return "", fsDenied(raw)
	}
	return resolved, nil
}

func resolveFollowingLinks(path string, depth int) (string, bool) {
	// Follow symlinks iteratively (including dangling links) up to maxSymlinkHops.
	if depth > maxSymlinkHops {
		return "", false
	}
	existing, rest := existingAncestor(path)
	var resolved string
	if existing == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", false
		}
		resolved = wd
	} else {
		c, err := filepath.EvalSymlinks(existing)
		if err != nil {
			return "", false
		}
		abs, err := filepath.Abs(c)
		if err != nil {
			return "", false
		}
		resolved = abs
	}

	for i, seg := range rest {
		resolved = filepath.Join(resolved, seg)
		info, err := os.Lstat(resolved)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(resolved)
			if err != nil {
				return "", false
			}
			next := target
			if !filepath.IsAbs(next) {
				next = filepath.Join(filepath.Dir(resolved), target)
			}
			for _, rem := range rest[i+1:] {
				next = filepath.Join(next, rem)
			}
			return resolveFollowingLinks(NormalizePath(next), depth+1)
		}
	}
	return resolved, true
}

func underAny(roots []string, path string) bool {
	for _, root := range roots {
		if path == root {
			return true
		}
		prefix := root
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// NormalizePath cleans "." and ".." segments lexically without touching the filesystem.
func NormalizePath(path string) string {
	return filepath.Clean(path)
}

func existingAncestor(path string) (string, []string) {
	// Walk upward until os.Stat succeeds (following symlinks), collecting missing tail segments.
	var rest []string
	cur := path
	for {
		if _, err := os.Stat(cur); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		rest = append(rest, filepath.Base(cur))
		cur = parent
	}
	slices.Reverse(rest)
	return cur, rest
}

// CanonicalizeLoose resolves the deepest existing ancestor canonically and re-attaches
// any non-existent trailing path segments.
func CanonicalizeLoose(path string) (string, bool) {
	// Resolve existing prefix via EvalSymlinks, then join remaining segments.
	existing, rest := existingAncestor(path)
	var resolved string
	if existing == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", false
		}
		resolved = wd
	} else {
		c, err := filepath.EvalSymlinks(existing)
		if err != nil {
			return "", false
		}
		abs, err := filepath.Abs(c)
		if err != nil {
			return "", false
		}
		resolved = abs
	}
	for _, seg := range rest {
		resolved = filepath.Join(resolved, seg)
	}
	return resolved, true
}

// HttpScope controls which hosts and IP addresses a run's HTTP client may reach.
type HttpScope struct {
	scoped         bool
	allowedHosts   []string
	denyPrivateIPs bool
}

// UnrestrictedHttp returns an HttpScope permitting any reachable host and IP.
func UnrestrictedHttp() HttpScope {
	return HttpScope{}
}

// ScopedHttp returns an HttpScope that denies private/reserved IPs by default.
func ScopedHttp() HttpScope {
	return HttpScope{scoped: true, denyPrivateIPs: true}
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

func normalizeHost(host string) string {
	host = strings.TrimSpace(host)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	host = strings.ToLower(host)
	return strings.TrimSuffix(host, ".")
}

func hostIsAllowed(allowed, host string) bool {
	if suffix, ok := strings.CutPrefix(allowed, "*."); ok {
		return suffix != "" &&
			len(host) > len(suffix)+1 &&
			strings.HasSuffix(host, suffix) &&
			host[len(host)-len(suffix)-1] == '.'
	}
	return allowed == host
}

func v4FromHalves(high, low uint16) [4]byte {
	return [4]byte{byte(high >> 8), byte(high), byte(low >> 8), byte(low)}
}

func isPrivateV4(octets [4]byte) bool {
	a, b, c := octets[0], octets[1], octets[2]
	return a == 0 ||
		a == 127 ||
		a == 10 ||
		(a == 172 && b >= 16 && b <= 31) ||
		(a == 192 && b == 168) ||
		(a == 169 && b == 254) ||
		(a == 100 && b >= 64 && b <= 127) ||
		(a == 192 && b == 0 && (c == 0 || c == 2)) ||
		(a == 198 && (b == 18 || b == 19)) ||
		(a == 198 && b == 51 && c == 100) ||
		(a == 203 && b == 0 && c == 113) ||
		a >= 224
}

func isPrivateV6(ip netip.Addr) bool {
	// Check unspecified, loopback, IPv4-mapped, reserved prefixes, NAT64, and 6to4.
	if ip.IsUnspecified() || ip.IsLoopback() {
		return true
	}
	if ip.Is4In6() {
		return isPrivateV4(ip.Unmap().As4())
	}
	raw := ip.As16()
	var seg [8]uint16
	for i := range 8 {
		seg[i] = binary.BigEndian.Uint16(raw[i*2 : i*2+2])
	}
	// ULA (fc00::/7), link-local (fe80::/10), site-local (fec0::/10), multicast (ff00::/8).
	if seg[0]&0xfe00 == 0xfc00 || seg[0]&0xffc0 == 0xfe80 || seg[0]&0xffc0 == 0xfec0 || seg[0]&0xff00 == 0xff00 {
		return true
	}
	// Documentation (2001:db8::/32), Teredo (2001::/32), RFC 6666 discard-only (100::/64).
	if (seg[0] == 0x2001 && (seg[1] == 0x0db8 || seg[1] == 0)) ||
		(seg[0] == 0x0100 && seg[1] == 0 && seg[2] == 0 && seg[3] == 0) {
		return true
	}
	// IPv4-compatible (::a.b.c.d) and RFC 2765 IPv4-translated (::ffff:0:a.b.c.d).
	if (seg[0] == 0 && seg[1] == 0 && seg[2] == 0 && seg[3] == 0 && seg[4] == 0 && seg[5] == 0) ||
		(seg[0] == 0 && seg[1] == 0 && seg[2] == 0 && seg[3] == 0 && seg[4] == 0xffff && seg[5] == 0) {
		return isPrivateV4(v4FromHalves(seg[6], seg[7]))
	}
	// NAT64: RFC 6052 well-known prefix (64:ff9b::/96) and RFC 8215 local-use (64:ff9b:1::/48).
	if seg[0] == 0x0064 && seg[1] == 0xff9b {
		if seg[2] == 1 {
			return true
		}
		if seg[2] == 0 && seg[3] == 0 && seg[4] == 0 && seg[5] == 0 {
			return isPrivateV4(v4FromHalves(seg[6], seg[7]))
		}
	}
	// 6to4 (2002::/16) embeds an IPv4 address in segments 1..2.
	if seg[0] == 0x2002 {
		return isPrivateV4(v4FromHalves(seg[1], seg[2]))
	}
	return false
}

const (
	firstDigestOffset  uint64 = 0xcbf29ce484222325
	firstDigestPrime   uint64 = 0x00000100000001b3
	secondDigestOffset uint64 = 0x84222325cbf29ce4
	secondDigestPrime  uint64 = 0x9e3779b97f4a7c15
)

// Digest computes a deterministic 128-bit dual-lane FNV-1a digest over length-prefixed fields.
type Digest struct {
	first  uint64
	second uint64
}

// NewDigest initializes a dual-lane FNV-1a Digest.
func NewDigest() Digest {
	return Digest{first: firstDigestOffset, second: secondDigestOffset}
}

// Bytes mixes raw bytes into both hash lanes.
func (d *Digest) Bytes(data []byte) {
	for _, b := range data {
		d.first = (d.first ^ uint64(b)) * firstDigestPrime
		d.second = (d.second ^ uint64(b)) * secondDigestPrime
	}
}

// Count mixes a little-endian uint64 count into the digest.
func (d *Digest) Count(n int) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(n))
	d.Bytes(buf[:])
}

// Text mixes a length-prefixed UTF-8 string into the digest.
func (d *Digest) Text(s string) {
	d.Count(len(s))
	d.Bytes([]byte(s))
}

// FinishWith formats the 128-bit digest with the given prefix.
func (d Digest) FinishWith(prefix string) string {
	return fmt.Sprintf("%s:%016x%016x", prefix, d.first, d.second)
}

// ScopeDigest computes the deterministic host-identity digest for a run's parts,
// filesystem scope, HTTP scope, environment keys, and working directory.
func ScopeDigest(parts []string, fsScope FsScope, httpScope HttpScope, envKeys []string, cwd string) string {
	// Mix parts and filesystem scope.
	d := NewDigest()
	d.Count(len(parts))
	for _, p := range parts {
		d.Text(p)
	}
	if !fsScope.restricted {
		d.Text("fs:unrestricted")
	} else {
		d.Text("fs:roots")
		roots := make([]string, len(fsScope.roots))
		for i, r := range fsScope.roots {
			if c, ok := CanonicalizeLoose(r); ok {
				roots[i] = c
			} else {
				roots[i] = NormalizePath(r)
			}
		}
		slices.Sort(roots)
		d.Count(len(roots))
		for _, r := range roots {
			d.Text(r)
		}
	}

	// Mix HTTP scope, sorted environment keys, and canonicalized cwd.
	if !httpScope.scoped {
		d.Text("http:unrestricted")
	} else {
		d.Text("http:scoped")
		var deny byte
		if httpScope.denyPrivateIPs {
			deny = 1
		}
		d.Bytes([]byte{deny})
		hosts := append([]string(nil), httpScope.allowedHosts...)
		slices.Sort(hosts)
		d.Count(len(hosts))
		for _, h := range hosts {
			d.Text(h)
		}
	}
	keys := append([]string(nil), envKeys...)
	slices.Sort(keys)
	d.Count(len(keys))
	for _, k := range keys {
		d.Text(k)
	}
	resolvedCwd := cwd
	if c, ok := CanonicalizeLoose(cwd); ok {
		resolvedCwd = c
	}
	d.Text(resolvedCwd)
	return d.FinishWith("isojs-std:v1")
}
