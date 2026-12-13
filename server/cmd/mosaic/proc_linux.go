package main

import "syscall"

// dieWithParent: if the mosaic is killed outright (SIGKILL), its ffmpegs die with it
// instead of holding the cameras open.
func dieWithParent() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
