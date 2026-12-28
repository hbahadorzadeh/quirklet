package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/quirklet/quirklet/internal/local"
)

func running(home string) bool {
	_, err := post(home, "/control/status", struct{}{})
	return err == nil
}
func portOccupied() bool {
	c, err := net.DialTimeout("tcp4", addr, 250*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
func serveForeground(home string) error {
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	// An OS lock prevents two services writing the same state, even on different ports.
	lock, err := os.OpenFile(filepath.Join(home, "service.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another service is using this Quirklet home")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	defer l.Close()
	store, err := local.Open(home)
	if err != nil {
		return err
	}
	token, err := local.Token(home)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	server := local.Server(store, token, addr, cancel)
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		timeout, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if server.Shutdown(timeout) != nil {
			_ = server.Close()
		}
		close(done)
	}()
	fmt.Println("Quirklet listening at http://" + addr + "/")
	err = server.Serve(l)
	cancel()
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func startService(home string) error {
	if running(home) {
		fmt.Println("Quirklet is already running at http://" + addr + "/")
		return nil
	}
	if portOccupied() {
		return errors.New("port occupied by another or older service; stop it first or choose QUIRKLET_PORT")
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	logPath := filepath.Join(home, "service.log")
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "serve", "--foreground")
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(8 * time.Second)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err = <-exited:
			if running(home) {
				fmt.Println("Quirklet is already running at http://" + addr + "/")
				return nil
			}
			return fmt.Errorf("service exited (%v); see %s", err, logPath)
		case <-tick.C:
			if running(home) {
				fmt.Println("Quirklet is running in the background at http://" + addr + "/\nLogs: " + logPath)
				return nil
			}
		case <-deadline:
			_ = cmd.Process.Kill()
			return fmt.Errorf("service did not start; see %s", logPath)
		}
	}
}
func stopService(home string) error {
	if !running(home) {
		if portOccupied() || !serviceLockFree(home) {
			return errors.New("cannot stop another or older service on this port or Quirklet home")
		}
		fmt.Println("Quirklet is not running")
		return nil
	}
	if _, err := post(home, "/control/stop", struct{}{}); err != nil {
		return err
	}
	for i := 0; i < 60; i++ {
		if !portOccupied() && serviceLockFree(home) {
			fmt.Println("Quirklet stopped")
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("service did not stop in time")
}

// The listener can close before outstanding requests finish and release the lock.
func serviceLockFree(home string) bool {
	f, err := os.Open(filepath.Join(home, "service.lock"))
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return false
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return true
}
