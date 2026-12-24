package server

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

func loginName() string {
	if name := os.Getenv("WEB_USERNAME"); name != "" {
		return name
	}
	return "admin"
}

func listenAddress() (string, error) {
	host, port := os.Getenv("WEB_HOST"), os.Getenv("WEB_PORT")
	configured := host != "" || port != "" || os.Getenv("WEB_USERNAME") != ""
	legacy := os.Getenv("WEB_ADDR")
	if host == "" && port == "" && legacy != "" {
		// Existing native configurations and the container's internal listener.
		var err error
		host, port, err = net.SplitHostPort(legacy)
		if err != nil {
			return "", fmt.Errorf("invalid WEB_ADDR")
		}
	} else {
		if host == "" {
			host = "127.0.0.1"
		}
		if port == "" {
			port = "8787"
		}
		if net.ParseIP(host) == nil {
			return "", fmt.Errorf("WEB_HOST must be an IP address")
		}
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return "", fmt.Errorf("WEB_PORT must be between 1 and 65535")
	}
	if name := loginName(); strings.ContainsAny(name, ":\r\n") || strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("invalid WEB_USERNAME")
	}
	password, set := os.LookupEnv("WEB_PASSWORD")
	if !net.ParseIP(host).IsLoopback() && len(password) < 16 {
		return "", fmt.Errorf("set WEB_PASSWORD (16+ bytes)")
	}
	if password == "" && (set || configured) {
		return "", fmt.Errorf("WEB_PASSWORD is required")
	}
	return net.JoinHostPort(host, port), nil
}
