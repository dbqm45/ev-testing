package netfault

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

// Proxy is a standalone TCP proxy that applies a Link's conditions to every
// connection passing through it. It lets you put real hardware chargers (or
// any other OCPP client) behind the same fault injection the virtual fleet
// uses: point the charger at the proxy and the proxy at the CPMS.
type Proxy struct {
	Listen   string
	Upstream string
	Link     *Link
	Logger   *slog.Logger
}

// Serve accepts connections until ctx is cancelled.
func (p *Proxy) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", p.Listen)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	for {
		client, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go p.handle(ctx, client)
	}
}

func (p *Proxy) handle(ctx context.Context, client net.Conn) {
	defer client.Close()
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	upstream, err := p.Link.Dial(dctx, "tcp", p.Upstream)
	cancel()
	if err != nil {
		if p.Logger != nil {
			p.Logger.Info("upstream dial failed", "client", client.RemoteAddr(), "err", err)
		}
		return
	}
	defer upstream.Close()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); io.Copy(upstream, client); upstream.Close() }()
	go func() { defer wg.Done(); io.Copy(client, upstream); client.Close() }()
	wg.Wait()
}

// conditionsDTO is the JSON form of Conditions used by the control API, with
// human readable durations.
type conditionsDTO struct {
	Down          bool    `json:"down"`
	Silent        bool    `json:"silent"`
	Blackhole     bool    `json:"blackhole"`
	Latency       string  `json:"latency,omitempty"`
	Jitter        string  `json:"jitter,omitempty"`
	LossPercent   float64 `json:"loss_percent,omitempty"`
	BandwidthKbps int     `json:"bandwidth_kbps,omitempty"`
	DNSFailure    bool    `json:"dns_failure"`
	TLSFailure    bool    `json:"tls_failure"`
}

func toDTO(c Conditions) conditionsDTO {
	d := conditionsDTO{Down: c.Down, Silent: c.Silent, Blackhole: c.Blackhole, LossPercent: c.Loss * 100,
		BandwidthKbps: c.BandwidthKbps, DNSFailure: c.DNSFailure, TLSFailure: c.TLSFailure}
	if c.Latency > 0 {
		d.Latency = c.Latency.String()
	}
	if c.Jitter > 0 {
		d.Jitter = c.Jitter.String()
	}
	return d
}

func fromDTO(d conditionsDTO) (Conditions, error) {
	c := Conditions{Down: d.Down, Silent: d.Silent, Blackhole: d.Blackhole, Loss: d.LossPercent / 100,
		BandwidthKbps: d.BandwidthKbps, DNSFailure: d.DNSFailure, TLSFailure: d.TLSFailure}
	var err error
	if d.Latency != "" {
		if c.Latency, err = time.ParseDuration(d.Latency); err != nil {
			return c, err
		}
	}
	if d.Jitter != "" {
		if c.Jitter, err = time.ParseDuration(d.Jitter); err != nil {
			return c, err
		}
	}
	return c, nil
}

// ControlHandler exposes the link over HTTP:
//
//	GET  /conditions          current conditions
//	PUT  /conditions          replace conditions (JSON body)
//	POST /reset               abort open connections with TCP RST
func ControlHandler(l *Link) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /conditions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(toDTO(l.Conditions()))
	})
	mux.HandleFunc("PUT /conditions", func(w http.ResponseWriter, r *http.Request) {
		var d conditionsDTO
		if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		c, err := fromDTO(d)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		l.Set(c)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(toDTO(l.Conditions()))
	})
	mux.HandleFunc("POST /reset", func(w http.ResponseWriter, r *http.Request) {
		l.Reset()
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
