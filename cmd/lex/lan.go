package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

var errLocalOnly = errors.New("keeping Lex on localhost")

func confirmLAN() error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errLocalOnly
	}
	fmt.Println("Only enable this on a trusted network behind a firewall.")
	fmt.Println("Lex will restart on all interfaces. HTTP sends passwords and media unencrypted.")
	fmt.Print("Allow other devices on your home network to connect to Lex? [y/N] ")
	return readLANChoice(bufio.NewReader(os.Stdin))
}

func readLANChoice(in *bufio.Reader) error {
	answer, err := in.ReadString('\n')
	answer = strings.TrimSpace(answer)
	if err == nil && (strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")) {
		return nil
	}
	return errLocalOnly
}

func adminCredentials() (string, string, error) {
	fmt.Print("First administrator username: ")
	name, err := bufio.NewReader(os.Stdin).ReadString('\n')
	name = strings.TrimSpace(name)
	if err != nil || name == "" {
		return "", "", errors.New("enter a username")
	}
	password, err := readNewPassword(os.Stdin, os.Stdout, name)
	return name, password, err
}

func prepareLAN(base string, confirm func() error, credentials func() (string, string, error)) error {
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(base + "/api/public/info")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var info struct{ SetupRequired *bool }
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&info) != nil || info.SetupRequired == nil {
		return errors.New("could not verify Lex setup status")
	}
	if err := confirm(); err != nil {
		return err
	}
	if !*info.SetupRequired {
		return nil
	}
	name, password, err := credentials()
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"name": name, "password": password})
	if err != nil {
		return err
	}
	result, err := client.Post(base+"/api/setup", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer result.Body.Close()
	if result.StatusCode != 200 {
		var msg struct{ Error string }
		_ = json.NewDecoder(result.Body).Decode(&msg)
		return fmt.Errorf("admin setup failed (%s) %s", result.Status, msg.Error)
	}
	return nil
}

func printLANAddresses(port int) {
	fmt.Printf("LAN access enabled. Sign in using your server's address on port %d.\n", port)
	addresses, _ := net.InterfaceAddrs()
	for _, addr := range addresses {
		if ip, ok := addr.(*net.IPNet); ok && ip.IP.To4() != nil && ip.IP.IsPrivate() {
			fmt.Printf("  http://%s:%d\n", ip.IP, port)
		}
	}
}
