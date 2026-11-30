package main

import (
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	validRemoteIDRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	validRemoteHostRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,253}$`)
)

func validateRemoteID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.HasPrefix(id, "-") || !validRemoteIDRe.MatchString(id) {
		return "", fmt.Errorf("invalid remote session ID")
	}
	return id, nil
}

func validateRemoteHost(host string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" || strings.HasPrefix(host, "-") {
		return "", fmt.Errorf("invalid remote host")
	}
	if net.ParseIP(host) != nil {
		return host, nil
	}
	if !validRemoteHostRe.MatchString(host) || strings.Contains(host, "..") {
		return "", fmt.Errorf("invalid remote hostname")
	}
	return host, nil
}

func validateRemotePort(port int) error {
	if port < 0 || port > 65535 {
		return fmt.Errorf("invalid remote port %d", port)
	}
	return nil
}

func validateLogPath(rawPath string) (string, error) {
	if strings.TrimSpace(rawPath) == "" {
		rawPath = "debug.log"
	}
	clean := filepath.Clean(strings.TrimSpace(rawPath))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.Contains(clean, "..") {
		return "", fmt.Errorf("disallowed log path traversal")
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".log") && !strings.HasSuffix(strings.ToLower(clean), ".txt") {
		return "", fmt.Errorf("only .log or .txt files may be opened")
	}
	return clean, nil
}
