//go:build unix

package cli

import "syscall"

// privateUmask makes files the server creates from now on unreadable to group and others.
func privateUmask() { syscall.Umask(0o077) }
