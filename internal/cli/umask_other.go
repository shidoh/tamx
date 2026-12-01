//go:build !unix

package cli

// privateUmask is a no-op where there is no umask.
func privateUmask() {}
