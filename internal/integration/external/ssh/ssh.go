package ssh

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// SSHTarget describes a trusted OpenSSH configuration and the pi-env package.
// KnownHostsFile contains the verified host key under HostKeyAlias.
type SSHTarget struct {
	Host           string
	User           string
	Port           int
	HostKeyAlias   string
	KnownHostsFile string
	IdentityFile   string
	IdentityAgent  string
	ConfigFile     string
	ControlPath    string
	Executable     string
	Daemon         string
	// LoginShell starts the daemon through $SHELL -lc on POSIX hosts.
	// Use a POSIX host when setting it for a preinstalled daemon.
	LoginShell bool
	// DeployDir is an absolute path to trusted local pi-env packages. Leave it
	// empty to use a preinstalled Daemon on the host.
	DeployDir string
}

var (
	sshField = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.:-]*$`)
	// OpenSSH joins command arguments for the remote shell. Keep every
	// component literal on POSIX shells, PowerShell and cmd.exe.
	daemonPath = regexp.MustCompile(`^(?:[a-zA-Z]:/|/)?[a-zA-Z0-9_.][a-zA-Z0-9_./+-]*$`)
)

func sshPath(value string) (string, error) {
	if value == "" || strings.ContainsAny(value, `"$`) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", errors.New("invalid SSH configuration path")
	}
	value = filepath.ToSlash(value)
	return `"` + strings.ReplaceAll(value, "%", "%%") + `"`, nil
}

func (t SSHTarget) arguments() ([]string, error) {
	_, ipErr := netip.ParseAddr(t.Host)
	validIP := ipErr == nil && !strings.Contains(t.Host, "%")
	validHost := sshField.MatchString(t.Host) || validIP
	validUser := t.User == "" || sshField.MatchString(t.User)
	if !validHost || !validUser || !sshField.MatchString(t.HostKeyAlias) || t.Port < 0 || t.Port > 65535 {
		return nil, errors.New("invalid SSH host, alias, user or port")
	}
	if t.DeployDir != "" && (t.Daemon != "" || !filepath.IsAbs(t.DeployDir)) {
		return nil, errors.New("use either a remote Daemon or an absolute local DeployDir")
	}
	if t.Daemon == "" {
		t.Daemon = "pi-env"
	}
	if !daemonPath.MatchString(t.Daemon) {
		return nil, errors.New("expected a literal pi-env executable path without shell syntax")
	}
	var args []string
	if t.ConfigFile != "" {
		args = append(args, "-F", t.ConfigFile)
	}
	args = append(args, "-T", "-a", "-x")
	options := func(values ...string) {
		for _, value := range values {
			args = append(args, "-o", value)
		}
	}
	options("BatchMode=yes", "ClearAllForwardings=yes", "ForwardAgent=no", "ForwardX11=no",
		"ControlMaster=no", "RemoteCommand=none", "PermitLocalCommand=no", "SendEnv=-*",
		"ConnectTimeout=15", "ServerAliveInterval=15", "StrictHostKeyChecking=yes",
		"GlobalKnownHostsFile=none", "IgnoreUnknown=KnownHostsCommand", "KnownHostsCommand=none",
		"VerifyHostKeyDNS=no", "UpdateHostKeys=no", "HostKeyAlias="+t.HostKeyAlias)
	for _, item := range []struct{ name, value string }{
		{"UserKnownHostsFile", t.KnownHostsFile},
		{"ControlPath", t.ControlPath},
		{"IdentityFile", t.IdentityFile},
		{"IdentityAgent", t.IdentityAgent},
	} {
		if item.value == "" && item.name != "UserKnownHostsFile" {
			continue
		}
		path, err := sshPath(item.value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", item.name, err)
		}
		options(item.name + "=" + path)
	}
	if t.ControlPath == "" {
		options("ControlPath=none")
	}
	if t.IdentityFile != "" {
		options("IdentitiesOnly=yes")
	}
	if t.IdentityAgent != "" {
		options("PreferredAuthentications=publickey", "GSSAPIAuthentication=no", "HostbasedAuthentication=no",
			"PKCS11Provider=none", "AddKeysToAgent=no")
	}
	if t.User != "" {
		args = append(args, "-l", t.User)
	}
	if t.Port != 0 {
		args = append(args, "-p", strconv.Itoa(t.Port))
	}
	command := t.Daemon
	if t.LoginShell && t.DeployDir == "" {
		command = loginCommand("'" + command + "'")
	}
	return append(args, "--", t.Host, command), nil
}

// Prepare validates an SSH target without dialing it. The returned function
// performs optional installation when a connection is requested.
func (target SSHTarget) Prepare() (func(context.Context) (string, []string, error), error) {
	args, err := target.arguments()
	if err != nil {
		return nil, err
	}
	exe := target.Executable
	if exe == "" {
		exe = "ssh"
	}
	return func(ctx context.Context) (string, []string, error) {
		if target.DeployDir == "" {
			return exe, slices.Clone(args), nil
		}
		installer := sshInstaller{
			executable: exe,
			prefix:     args[: len(args)-1 : len(args)-1],
			directory:  target.DeployDir,
			loginShell: target.LoginShell,
		}
		remotePath, err := installer.deploy(ctx)
		if err != nil {
			return "", nil, err
		}
		return exe, append(installer.prefix, remotePath), nil
	}, nil
}
