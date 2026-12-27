package main

import (
	"bufio"
	"log"
	"os"
	"strings"

	"golang.org/x/sys/unix"
	"piktjure/internal/gallery"
)

// Only consume commands from a foreground terminal, never from a pipe.
func terminalApprovals(g *gallery.Gallery) {
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
		return
	}
	fg, e := unix.IoctlGetInt(int(os.Stdin.Fd()), unix.TIOCGPGRP)
	if e == nil && fg > 0 && fg != unix.Getpgrp() {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) != 2 || !strings.EqualFold(parts[0], "approve") {
			log.Print("To approve a browser, type approve CODE")
			continue
		}
		if e := g.Approve(parts[1]); e != nil {
			log.Print(e)
			continue
		}
		log.Print("Browser approved")
	}
}
