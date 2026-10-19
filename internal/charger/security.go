package charger

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Security configures the OCPP Security Profile of a charger (OCPP 1.6
// security whitepaper, OCPP 2.0.1 part 2 A00).
type Security struct {
	// Profile: 0 none, 1 HTTP Basic auth, 2 TLS + Basic auth, 3 TLS with a
	// client certificate.
	Profile int
	// Password for HTTP Basic auth (user = charge point identity), profiles
	// 1 and 2. The CPMS can change it (SetVariables / ChangeConfiguration).
	Password string
	// TLS configures wss connections: trusted CPMS roots and, for profile 3,
	// the client certificate.
	TLS *tls.Config
	// Organization is reported as SecurityCtrlr.OrganizationName.
	Organization string
}

type securityEvent struct {
	typ, techInfo string
	at            time.Time
}

// securityEventReq is SecurityEventNotification, identical in OCPP 1.6
// (security extension) and 2.0.1.
type securityEventReq struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	TechInfo  string    `json:"techInfo,omitempty"`
}

// handshakeHeader returns the WebSocket handshake headers including Basic
// auth for profiles 1 and 2.
func (c *Charger) handshakeHeader() http.Header {
	h := c.opts.Header.Clone()
	if h == nil {
		h = http.Header{}
	}
	c.mu.Lock()
	pw := c.password
	c.mu.Unlock()
	if p := c.opts.Security.Profile; (p == 1 || p == 2) && pw != "" {
		h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.opts.ID+":"+pw)))
	}
	return h
}

// classifyDialError records security relevant connection failures: a CPMS
// refusing the credentials and TLS problems.
func (c *Charger) classifyDialError(err error, resp *http.Response) {
	if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
		c.event("auth_rejected", fmt.Sprintf("HTTP %d during WebSocket upgrade", resp.StatusCode))
		return
	}
	if err == nil {
		return
	}
	var verify *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &verify), errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid):
		c.event("tls_failed", "CPMS certificate rejected: "+err.Error())
		c.queueSecurityEvent("InvalidCsmsCertificate", err.Error())
	case strings.Contains(err.Error(), "tls:"):
		c.event("tls_failed", err.Error())
	}
}

// queueSecurityEvent stores a security event; it is sent with
// SecurityEventNotification once the charger is online. Only chargers with
// a security profile send them (CPMS without the security extension would
// answer NotImplemented).
func (c *Charger) queueSecurityEvent(typ, techInfo string) {
	if c.opts.Security.Profile == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.secEvents) < 50 {
		c.secEvents = append(c.secEvents, securityEvent{typ: typ, techInfo: techInfo, at: time.Now().UTC()})
	}
}

func (c *Charger) sendSecurityEvents(ctx context.Context) {
	for ctx.Err() == nil {
		c.mu.Lock()
		if len(c.secEvents) == 0 {
			c.mu.Unlock()
			return
		}
		ev := c.secEvents[0]
		c.mu.Unlock()
		info := ev.techInfo
		if len(info) > 255 {
			info = info[:255]
		}
		err := c.doCall(ctx, "SecurityEventNotification", &securityEventReq{Type: ev.typ, Timestamp: ev.at, TechInfo: info}, nil)
		if errors.Is(err, ErrOffline) || errors.Is(err, ErrConnLost) || errors.Is(err, ErrTimeout) {
			return
		}
		c.mu.Lock()
		c.secEvents = c.secEvents[1:]
		c.mu.Unlock()
		if err == nil {
			c.event("security_event:"+ev.typ, ev.techInfo)
		}
	}
}

// SetPassword changes the Basic auth password locally (a misconfigured or
// replaced charger) and reconnects with it.
func (c *Charger) SetPassword(password string) {
	c.mu.Lock()
	c.password = password
	c.mu.Unlock()
	c.event("password_set", "local")
	c.drop("password changed locally")
}

// Password returns the current Basic auth password.
func (c *Charger) Password() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.password
}

// setPasswordByCPMS applies a password sent by the CPMS (2.0.1
// SecurityCtrlr.BasicAuthPassword, 1.6 AuthorizationKey). The charger
// reconnects with it, as the specifications require.
func (c *Charger) setPasswordByCPMS(password string) string {
	if n := len(password); n < 16 || n > 40 {
		return "Rejected"
	}
	c.mu.Lock()
	c.password = password
	c.mu.Unlock()
	c.event("password_changed", "set by the CPMS")
	c.queueSecurityEvent("ReconfigurationOfSecurityParameters", "basic auth password changed")
	if p := c.opts.Security.Profile; p == 1 || p == 2 {
		go func() {
			time.Sleep(time.Second) // let the confirmation leave
			c.drop("reconnecting with the new password")
		}()
	}
	return "Accepted"
}

// setAuthorizationKey handles OCPP 1.6 ChangeConfiguration AuthorizationKey
// (the password, hex encoded).
func (c *Charger) setAuthorizationKey(value string) string {
	pw, err := hex.DecodeString(value)
	if err != nil {
		return "Rejected"
	}
	return c.setPasswordByCPMS(string(pw))
}
