//go:build !unix

package main

import "os/exec"

func configureDetached(cmd *exec.Cmd) {}
