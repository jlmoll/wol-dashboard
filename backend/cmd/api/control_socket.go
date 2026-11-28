package main

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"
)

func listenControl(path string, handler http.Handler, log *slog.Logger) error {
	if path == "" {
		return nil
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("la ruta de control no es un socket")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err = os.Chmod(path, 0600); err != nil {
		listener.Close()
		return err
	}
	if err = os.Chown(path, 1000, 1000); err != nil {
		listener.Close()
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("socket de Pulso", "error", err)
		}
	}()
	return nil
}
