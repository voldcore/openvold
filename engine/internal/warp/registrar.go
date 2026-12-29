package warp

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// defaultRateLimitPause is the pause used when Cloudflare answers a
	// registration with 429 but gives no usable Retry-After value.
	defaultRateLimitPause = 15 * time.Second
	// minRegistrationInterval keeps new WARP device registrations at most one
	// per three seconds so Cloudflare does not rate-limit the home address.
	minRegistrationInterval = 3 * time.Second
	// maxRateLimitPause bounds how long a rate-limit answer can keep new
	// registrations out. A larger server value is clamped so a bad header
	// cannot freeze the pool for hours.
	maxRateLimitPause = 5 * time.Minute
)

// RegistrationWindow is the longest pause Cloudflare's registration rate limit
// can impose: a caller that needs a first exit before it can serve waits out one
// full window rather than failing on a pause that is about to end.
const RegistrationWindow = maxRateLimitPause

// registrationPausedError reports that Cloudflare asked for a pause before
// the next device registration. The pool schedules its retry from it instead
// of sleeping inside the registration path.
type registrationPausedError struct {
	retryAfter time.Duration
	reason     string
}

func (e *registrationPausedError) Error() string {
	return fmt.Sprintf("Cloudflare registration paused for %s: %s", e.retryAfter.Round(time.Second), e.reason)
}

// registrationPause returns the delay a failed registration asked for, or 0
// when the failure was not a rate limit.
func registrationPause(err error) time.Duration {
	var paused *registrationPausedError
	if errors.As(err, &paused) {
		return paused.retryAfter
	}
	return 0
}

// rateLimitedError reports a 429 from one registration host together with the
// pause that host asked for.
type rateLimitedError struct {
	retryAfter time.Duration
}

func (e *rateLimitedError) Error() string {
	return fmt.Sprintf("Cloudflare API HTTP 429 (retry after %s)", e.retryAfter.Round(time.Second))
}

const (
	defaultAPIBase   = "https://api.cloudflareclient.com/v0i1909051800"
	alternateAPIBase = "https://zero-trust-client.cloudflareclient.com/v0a2158"
	defaultPeer      = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="
)

var fallbackEndpoints = []string{
	"162.159.192.1:2408",
	"[2606:4700:d0::a29f:c001]:2408",
	"162.159.193.1:2408",
	"engage.cloudflareclient.com:2408",
}

type registration struct {
	ID            string
	Token         string
	PrivateKey    string
	PublicKey     string
	AddressV4     string
	AddressV6     string
	PeerPublicKey string
	Endpoint      string
	Endpoints     []string
}

type registrar struct {
	bases       []string
	client      *http.Client
	minInterval time.Duration

	mu          sync.Mutex
	blockedTill map[string]time.Time
	nextAllowed time.Time
}

func newRegistrar() *registrar {
	return &registrar{
		bases:       []string{defaultAPIBase, alternateAPIBase},
		minInterval: minRegistrationInterval,
		client: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				Proxy:               nil,
				ForceAttemptHTTP2:   false,
				MaxIdleConns:        4,
				IdleConnTimeout:     30 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
	}
}

// hosts returns the registration endpoints in preference order: the default
// API first, the zero-trust host second.
func (r *registrar) hosts() []string {
	if len(r.bases) != 0 {
		return r.bases
	}
	return []string{defaultAPIBase, alternateAPIBase}
}

// pickBase returns the first host in preference order that is not rate-limited.
// When every host is blocked it returns the shortest remaining pause so the
// caller can wait out the soonest recovery instead of the longest block.
func (r *registrar) pickBase(bases []string) (string, bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	var soonest time.Duration
	for _, base := range bases {
		until := r.blockedTill[base]
		if !until.After(now) {
			return base, true, 0
		}
		if wait := until.Sub(now); soonest == 0 || wait < soonest {
			soonest = wait
		}
	}
	return "", false, soonest
}

// pause records the rate-limit window for one host. Existing windows only grow,
// so overlapping answers cannot shorten one another.
func (r *registrar) pause(base string, wait time.Duration) {
	if wait <= 0 {
		wait = defaultRateLimitPause
	}
	if wait > maxRateLimitPause {
		wait = maxRateLimitPause
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.blockedTill == nil {
		r.blockedTill = make(map[string]time.Time)
	}
	if until := time.Now().Add(wait); until.After(r.blockedTill[base]) {
		r.blockedTill[base] = until
	}
}

// blocked reports how much longer the soonest rate-limited host stays blocked.
func (r *registrar) blocked(bases []string) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	var soonest time.Duration
	for _, base := range bases {
		if wait := r.blockedTill[base].Sub(now); wait > 0 && (soonest == 0 || wait < soonest) {
			soonest = wait
		}
	}
	return soonest
}

// reserveSlot waits until the next registration slice is free and claims it.
// The spacing is start-to-start: a failed attempt also consumes its slot, so
// retries cannot hammer Cloudflare faster than one new profile per interval.
func (r *registrar) reserveSlot(ctx context.Context) error {
	for {
		r.mu.Lock()
		now := time.Now()
		wait := time.Until(r.nextAllowed)
		if wait <= 0 {
			r.nextAllowed = now.Add(r.minInterval)
			r.mu.Unlock()
			return nil
		}
		r.mu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// register creates and enables one WARP device. Registrations are paced to at
// most one new profile per minRegistrationInterval. When the default host
// answers 429, the registration switches immediately to the zero-trust host
// instead of waiting out the pause; once the default host's pause expires it is
// preferred again. Only when every host is rate-limited does register return a
// pause for the pool to wait out.
func (r *registrar) register(ctx context.Context) (registration, error) {
	bases := r.hosts()
	if _, ok, wait := r.pickBase(bases); !ok {
		return registration{}, &registrationPausedError{retryAfter: wait, reason: "Cloudflare rate limit"}
	}
	if err := r.reserveSlot(ctx); err != nil {
		return registration{}, err
	}
	privateKey, publicKey, err := wireGuardKeypair()
	if err != nil {
		return registration{}, err
	}
	request := map[string]any{
		"key":           publicKey,
		"install_id":    "",
		"fcm_token":     "",
		"tos":           "2021-09-14T17:00:00.000+00:00",
		"model":         "PC",
		"serial_number": "",
		"locale":        "en_US",
		"warp_enabled":  true,
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return registration{}, err
	}
	var lastErr error
	for i := 0; i < len(bases); i++ {
		base, ok, wait := r.pickBase(bases)
		if !ok {
			if wait > 0 {
				return registration{}, &registrationPausedError{retryAfter: wait, reason: "Cloudflare rate limit"}
			}
			break
		}
		created, err := r.createDevice(ctx, base, payload)
		if err != nil {
			var limited *rateLimitedError
			if errors.As(err, &limited) {
				r.pause(base, limited.retryAfter)
				lastErr = &registrationPausedError{retryAfter: limited.retryAfter, reason: "Cloudflare rate limit"}
				continue
			}
			lastErr = fmt.Errorf("create WARP device: %w", err)
			continue
		}
		reg, err := r.completeDevice(ctx, base, created, privateKey, publicKey)
		if err != nil {
			var limited *rateLimitedError
			if errors.As(err, &limited) {
				r.pause(base, limited.retryAfter)
				return registration{}, &registrationPausedError{retryAfter: limited.retryAfter, reason: "Cloudflare rate limit"}
			}
			return registration{}, err
		}
		return reg, nil
	}
	if wait := r.blocked(bases); wait > 0 {
		return registration{}, &registrationPausedError{retryAfter: wait, reason: "Cloudflare rate limit"}
	}
	if lastErr == nil {
		lastErr = errors.New("create WARP device: no registration endpoint available")
	}
	return registration{}, lastErr
}

func (r *registrar) createDevice(ctx context.Context, base string, payload []byte) (deviceResult, error) {
	var created deviceEnvelope
	if err := r.doJSON(ctx, base, http.MethodPost, "/reg", payload, "", &created); err != nil {
		return deviceResult{}, err
	}
	device := created.device()
	if device.ID == "" || device.Token == "" {
		return deviceResult{}, errors.New("response omitted id or token")
	}
	return device, nil
}

func (r *registrar) completeDevice(ctx context.Context, base string, created deviceResult, privateKey, publicKey string) (registration, error) {
	current := created
	if !current.WARPEnabled || !hasDeviceAddresses(current) {
		if !current.WARPEnabled {
			enabled, err := json.Marshal(map[string]bool{"warp_enabled": true})
			if err != nil {
				return registration{}, err
			}
			var patched deviceEnvelope
			if err := r.doJSON(ctx, base, http.MethodPatch, "/reg/"+created.ID, enabled, created.Token, &patched); err != nil {
				return registration{}, fmt.Errorf("enable WARP device: %w", err)
			}
		}
		var fresh deviceEnvelope
		if err := r.doJSON(ctx, base, http.MethodGet, "/reg/"+created.ID, nil, created.Token, &fresh); err != nil {
			return registration{}, fmt.Errorf("read WARP device: %w", err)
		}
		current = fresh.device()
		if current.ID == "" {
			current.ID = created.ID
		}
		if current.Token == "" {
			current.Token = created.Token
		}
	}
	if !current.WARPEnabled {
		return registration{}, errors.New("read WARP device: WARP is not enabled")
	}
	addresses := current.Config.Interface.Addresses
	var peerPublicKey, endpoint string
	var endpoints []string
	if len(current.Config.Peers) != 0 {
		peer := current.Config.Peers[0]
		peerPublicKey = peer.PublicKey
		bases := []string{peer.Endpoint.V4, peer.Endpoint.V6, peer.Endpoint.Host}
		ports := []int{2408}
		for _, port := range peer.Endpoint.Ports {
			if port <= 0 || port > 65535 {
				continue
			}
			if port != 2408 {
				ports = append(ports, port)
			}
		}
		for _, port := range ports {
			for _, base := range bases {
				endpoints = append(endpoints, replaceEndpointPort(base, port))
			}
		}
		endpoints = append(endpoints, bases...)
	}
	endpoints = append(endpoints, fallbackEndpoints...)
	endpoints = uniqueEndpoints(endpoints)
	if peerPublicKey == "" {
		peerPublicKey = defaultPeer
	}
	if len(endpoints) != 0 {
		endpoint = endpoints[0]
	}
	if addresses.V4 == "" && addresses.V6 == "" {
		return registration{}, errors.New("read WARP device: config omitted both IP addresses")
	}
	return registration{
		ID:            current.ID,
		Token:         current.Token,
		PrivateKey:    privateKey,
		PublicKey:     publicKey,
		AddressV4:     addresses.V4,
		AddressV6:     addresses.V6,
		PeerPublicKey: peerPublicKey,
		Endpoint:      endpoint,
		Endpoints:     endpoints,
	}, nil
}

func hasDeviceAddresses(device deviceResult) bool {
	return device.Config.Interface.Addresses.V4 != "" || device.Config.Interface.Addresses.V6 != ""
}

func replaceEndpointPort(endpoint string, port int) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(endpoint)
	if err == nil {
		return net.JoinHostPort(host, strconv.Itoa(port))
	}
	if addr, err := netip.ParseAddr(endpoint); err == nil {
		return net.JoinHostPort(addr.String(), strconv.Itoa(port))
	}
	return net.JoinHostPort(endpoint, strconv.Itoa(port))
}

func uniqueEndpoints(endpoints []string) []string {
	seen := make(map[string]bool, len(endpoints))
	result := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		endpoint = strings.TrimSpace(endpoint)
		if endpoint == "" || seen[endpoint] {
			continue
		}
		seen[endpoint] = true
		result = append(result, endpoint)
	}
	return result
}

func (r *registrar) doJSON(ctx context.Context, base, method, path string, body []byte, token string, target any) error {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<(attempt-1)) * 2 * time.Second
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, reader)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("CF-Client-Version", "a-6.10-2158")
		req.Header.Set("User-Agent", "okhttp/3.12.1")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := r.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if resp.StatusCode == http.StatusTooManyRequests {
				return &rateLimitedError{retryAfter: parseRetryAfter(resp)}
			}
			// Registration replies can echo device credentials. Retain the
			// status for diagnostics without putting those replies into logs.
			lastErr = fmt.Errorf("Cloudflare API HTTP %d", resp.StatusCode)
			if resp.StatusCode < 500 {
				return lastErr
			}
			continue
		}
		if err := json.Unmarshal(data, target); err != nil {
			return fmt.Errorf("decode Cloudflare API response: %w", err)
		}
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("Cloudflare API request failed")
	}
	return lastErr
}

// parseRetryAfter turns Cloudflare's Retry-After header into a bounded pause.
func parseRetryAfter(resp *http.Response) time.Duration {
	value := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if value == "" {
		return defaultRateLimitPause
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds <= 0 {
			return defaultRateLimitPause
		}
		wait := time.Duration(seconds) * time.Second
		if wait > maxRateLimitPause {
			wait = maxRateLimitPause
		}
		return wait
	}
	if when, err := http.ParseTime(value); err == nil {
		wait := time.Until(when)
		if wait <= 0 {
			return defaultRateLimitPause
		}
		if wait > maxRateLimitPause {
			wait = maxRateLimitPause
		}
		return wait
	}
	return defaultRateLimitPause
}

func wireGuardKeypair() (string, string, error) {
	privateKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(privateKey.Bytes()), base64.StdEncoding.EncodeToString(privateKey.PublicKey().Bytes()), nil
}

// deviceEnvelope accepts both reply shapes Cloudflare uses: the default API
// wraps the device in {"result": ...}, while the zero-trust host returns the
// device object at the top level.
type deviceEnvelope struct {
	Result *deviceResult `json:"result"`
	deviceResult
}

func (e deviceEnvelope) device() deviceResult {
	if e.Result != nil {
		return *e.Result
	}
	return e.deviceResult
}

type deviceResult struct {
	ID          string `json:"id"`
	Token       string `json:"token"`
	WARPEnabled bool   `json:"warp_enabled"`
	Config      struct {
		Interface struct {
			Addresses struct {
				V4 string `json:"v4"`
				V6 string `json:"v6"`
			} `json:"addresses"`
		} `json:"interface"`
		Peers []struct {
			PublicKey string `json:"public_key"`
			Endpoint  struct {
				V4    string `json:"v4"`
				V6    string `json:"v6"`
				Host  string `json:"host"`
				Ports []int  `json:"ports"`
			} `json:"endpoint"`
		} `json:"peers"`
	} `json:"config"`
}
