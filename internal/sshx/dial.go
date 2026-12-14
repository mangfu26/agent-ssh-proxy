package sshx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"golang.org/x/crypto/ssh"

	"agent-ssh-proxy/internal/core"
)

// DialOptions describes one SSH connection attempt.
type DialOptions struct {
	Address    string
	Username   string
	Password   string
	PrivateKey []byte
	Passphrase string
	// KnownFingerprint is the persisted trusted host key fingerprint. Empty
	// means the host has not been trusted yet.
	KnownFingerprint string
	// TrustFingerprint is an explicit, per-request confirmation of the host
	// key fingerprint presented during this handshake. It never bypasses a
	// mismatch: it must equal the fingerprint observed right now.
	TrustFingerprint string
	Timeout          time.Duration
}

// DialResult is a successful SSH connection.
type DialResult struct {
	Client      *ssh.Client
	Fingerprint string
}

// Dial connects and authenticates. Host key trust is enforced by the callback:
// when the presented key is not the known one, a 409 APIError carrying the
// fingerprint is returned so the UI can confirm it.
func Dial(ctx context.Context, opts DialOptions) (*DialResult, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	auth, err := authMethods(opts)
	if err != nil {
		return nil, err
	}

	var observed string
	cfg := &ssh.ClientConfig{
		User:    opts.Username,
		Auth:    auth,
		Timeout: opts.Timeout,
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			observed = ssh.FingerprintSHA256(key)
			if opts.TrustFingerprint != "" {
				if observed != opts.TrustFingerprint {
					return &core.APIError{
						Status:      409,
						Code:        "host_key_mismatch",
						Message:     "the server presented host key " + observed + " which does not match the confirmed fingerprint " + opts.TrustFingerprint,
						Fingerprint: observed,
					}
				}
				return nil
			}
			if opts.KnownFingerprint == "" {
				return &core.APIError{
					Status:      409,
					Code:        "host_key_untrusted",
					Message:     "host key is not trusted yet; confirm fingerprint " + observed,
					Fingerprint: observed,
				}
			}
			if opts.KnownFingerprint != observed {
				return &core.APIError{
					Status:      409,
					Code:        "host_key_changed",
					Message:     "host key changed: expected " + opts.KnownFingerprint + ", presented " + observed,
					Fingerprint: observed,
				}
			}
			return nil
		},
	}

	dialer := &net.Dialer{Timeout: opts.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", opts.Address)
	if err != nil {
		return nil, core.Errorf(502, "connection_failed", "cannot connect to %s: %v", opts.Address, err)
	}
	if err := conn.SetDeadline(time.Now().Add(opts.Timeout)); err != nil {
		conn.Close()
		return nil, core.Errorf(502, "connection_failed", "cannot set deadline: %v", err)
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, opts.Address, cfg)
	if err != nil {
		conn.Close()
		var apiErr *core.APIError
		if errors.As(err, &apiErr) {
			return nil, apiErr
		}
		return nil, core.Errorf(502, "ssh_handshake_failed", "ssh handshake with %s failed: %v", opts.Address, err)
	}
	// The deadline was only meant to bound the handshake and auth.
	_ = conn.SetDeadline(time.Time{})
	return &DialResult{Client: ssh.NewClient(sshConn, chans, reqs), Fingerprint: observed}, nil
}

func authMethods(opts DialOptions) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if opts.Password != "" {
		password := opts.Password
		methods = append(methods,
			ssh.Password(password),
			ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = password
				}
				return answers, nil
			}),
		)
	}
	if len(opts.PrivateKey) > 0 {
		var (
			signer ssh.Signer
			err    error
		)
		if opts.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(opts.PrivateKey, []byte(opts.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(opts.PrivateKey)
		}
		if err != nil {
			return nil, core.Errorf(400, "invalid_private_key", "cannot parse private key: %v", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if len(methods) == 0 {
		return nil, core.Errorf(400, "missing_credential_secret", "credential has no usable secret")
	}
	return methods, nil
}

// verifiedFingerprint reports whether fp is the fingerprint of key.
func verifiedFingerprint(key ssh.PublicKey, fp string) error {
	if got := ssh.FingerprintSHA256(key); got != fp {
		return fmt.Errorf("fingerprint mismatch: got %s", got)
	}
	return nil
}
