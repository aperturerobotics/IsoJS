package std

import (
	"maps"
)

// Host holds the machine capabilities injected by the embedder's composition root.
type Host struct {
	// Env holds the machine's environment variables.
	Env map[string]string
	// Clock supplies wall-clock timestamps and sleep operations.
	Clock Clock
	// Secrets stores secret values behind opaque handles.
	Secrets Secrets
	// Cwd is the base directory for relative fs and process.exec paths.
	Cwd string
	// UserAgent is the default User-Agent header for requests that do not set one.
	UserAgent string
	// FsScope restricts paths accessible to fs and process.exec.
	FsScope FsScope
	// HttpScope restricts hosts accessible to fetch.
	HttpScope HttpScope
}

// NewHost returns a Host at cwd with default environment, clock, secrets, and unrestricted scopes.
func NewHost(cwd string) Host {
	h := DefaultHost()
	if cwd != "" {
		h.Cwd = cwd
	}
	return h
}

// WithEnv returns a copy of Host with a defensive copy of env.
func (h Host) WithEnv(env map[string]string) Host {
	// Clone env so external mutations cannot affect the configured Host.
	cloned := make(map[string]string, len(env))
	maps.Copy(cloned, env)
	h.Env = cloned
	return h
}

// WithClock returns a copy of Host using clock.
func (h Host) WithClock(clock Clock) Host {
	h.Clock = clock
	return h
}

// WithSecrets returns a copy of Host using secrets.
func (h Host) WithSecrets(secrets Secrets) Host {
	if secrets != nil {
		h.Secrets = secrets
	}
	return h
}

// WithUserAgent returns a copy of Host with the given default User-Agent string.
func (h Host) WithUserAgent(userAgent string) Host {
	h.UserAgent = userAgent
	return h
}

// WithFsScope returns a copy of Host with the given filesystem scope.
func (h Host) WithFsScope(fsScope FsScope) Host {
	h.FsScope = fsScope
	return h
}

// WithHttpScope returns a copy of Host with the given HTTP scope.
func (h Host) WithHttpScope(httpScope HttpScope) Host {
	h.HttpScope = httpScope
	return h
}
