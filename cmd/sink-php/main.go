/*
 * @file main.go
 * @brief Entry point: wires process signals to the command line and exits with its status code.
 * @author Santiago Caicedo
 */

// Command sink-php is a static analyzer that finds injection flaws in PHP.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
