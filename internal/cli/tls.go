package cli

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"strings"

	"github.com/snaphop/snaphop-cli/internal/mcp"
)

// hybridOnly is the TLS every https request uses (Stack ADR 0005; Stack ADR 0022, decision 5; ADR
// 0019 here): TLS 1.3, offering only the hybrid post-quantum X25519MLKEM768 exchange, and refusing a
// connection that settled on anything else. A host, or a proxy in between, that cannot do it is not
// reached: there is no opt-out.
func hybridOnly(roots *x509.CertPool) *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		RootCAs:          roots,
		VerifyConnection: func(state tls.ConnectionState) error {
			if state.CurveID != tls.X25519MLKEM768 {
				return mcp.ErrClassicalExchange
			}
			return nil
		},
	}
}

// newHTTPClient is the client every request goes through: hybrid-only TLS, localhost dialled at a
// loopback address, and no redirect followed, since one could carry a token to another host. roots,
// when set, are the certificates to trust in place of the system's.
func newHTTPClient(roots *x509.CertPool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialLocalhost(transport.DialContext)
	transport.TLSClientConfig = hybridOnly(roots)
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// localhostAddresses are where localhost is, as RFC 6761 has it, whatever a resolver says.
var localhostAddresses = []string{"127.0.0.1", "::1"}

// dialLocalhost dials localhost at a loopback address, never where a hosts file or a resolver would
// send it, since plain http to localhost carries a token unencrypted. Other addresses are dialled as
// given.
func dialLocalhost(dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, "localhost") {
			return dial(ctx, network, address)
		}
		var conn net.Conn
		for _, ip := range localhostAddresses {
			if conn, err = dial(ctx, network, net.JoinHostPort(ip, port)); err == nil {
				break
			}
		}
		return conn, err
	}
}
