package cli

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/snaphop/snaphop-cli/internal/mcp"
)

// tlsService is a fake product over https, whose TLS is configure's.
func tlsService(t *testing.T, configure func(*tls.Config)) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.CurveID != tls.X25519MLKEM768 {
			t.Errorf("the connection used %v", r.TLS.CurveID)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(tool(map[string]any{"maps": []any{}}).body))
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{}
	configure(s.TLS)
	s.StartTLS()
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return s, roots
}

// TestOnlyTheHybridExchangeIsOffered is Stack ADR 0005 and ADR 0019 here: every https request uses TLS
// 1.3 with X25519MLKEM768 alone, and a server that cannot do it is not reached. There is no opt-out.
func TestOnlyTheHybridExchangeIsOffered(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		configure func(*tls.Config)
		ok        bool
	}{
		"hybrid":                   {func(*tls.Config) {}, true},
		"classical only":           {func(c *tls.Config) { c.CurvePreferences = []tls.CurveID{tls.X25519, tls.CurveP256} }, false},
		"TLS 1.2 only":             {func(c *tls.Config) { c.MaxVersion = tls.VersionTLS12 }, false},
		"hybrid and more":          {func(c *tls.Config) { c.CurvePreferences = []tls.CurveID{tls.X25519, tls.X25519MLKEM768} }, true},
		"an untrusted certificate": {func(c *tls.Config) {}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server, roots := tlsService(t, tc.configure)
			h := newHarness(t, nil)
			if name == "an untrusted certificate" {
				roots = x509.NewCertPool()
			}
			h.http = newHTTPClient(roots)
			h.vars["SNAPHOP_MAPS_URL"] = server.URL + "/mcp"
			h.vars["SNAPHOP_TOKEN"] = controlPlaneToken
			o := h.maps("list-maps")
			if tc.ok {
				o.success(t)
				return
			}
			if p := o.failure(t, exitTransport, "TLS_REFUSED"); !*p.OutcomeKnown || !strings.Contains(p.Hint, "X25519MLKEM768") || strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("error %+v", p)
			}
		})
	}
}

func TestAClassicalExchangeIsRefused(t *testing.T) {
	t.Parallel()
	config := hybridOnly(nil)
	if config.MinVersion != tls.VersionTLS13 || len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("config %+v", config)
	}
	for curve, want := range map[tls.CurveID]error{tls.X25519: mcp.ErrClassicalExchange, tls.CurveP256: mcp.ErrClassicalExchange, tls.X25519MLKEM768: nil} {
		if err := config.VerifyConnection(tls.ConnectionState{CurveID: curve}); !errors.Is(err, want) {
			t.Errorf("%v: %v", curve, err)
		}
	}
	// Run's own client is this one.
	transport := defaults(Env{}).HTTP.Transport.(*http.Transport)
	if transport.TLSClientConfig.CurvePreferences[0] != tls.X25519MLKEM768 || transport.TLSClientConfig.VerifyConnection == nil {
		t.Fatal("the default client is not hybrid-only")
	}
}
