package metrics

import (
	"bytes"
	"context"
	"html/template"
	"net"
	"net/http"
	"syscall"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sys/unix"

	"github.com/letsencrypt/unbound_exporter/exporter"
)

const homePageTemplate string = `
<!DOCTYPE html>
<html>
	<head><title>Unbound Exporter</title></head>
	<body>
		<h1>Unbound Exporter</h1>
		<p><a href='{{ .MetricsPath }}'>Metrics</a></p>
		<p><a href='{{ .HealthPath }}'>Health</a></p>
	</body>
</html>
`

// homePageText renders the html template for the homepage with the user-configured links
func homePageText(metricsPath, healthPath string) []byte {
	tmpl := template.Must(template.New("homePage").Parse(homePageTemplate))

	var out bytes.Buffer
	err := tmpl.Execute(&out, struct {
		MetricsPath string
		HealthPath  string
	}{
		MetricsPath: metricsPath,
		HealthPath:  healthPath,
	})
	if err != nil {
		panic(err) // Unreachable: Template is static and known to be well-formed
	}
	return out.Bytes()
}

// NewMetricServer starts the http server on listenAddress.
// If reusePort is true, SO_REUSEPORT is set on the listen socket so that a new
// process can bind the address while the old one is still shutting down.
func NewMetricServer(listenAddress, metricsPath, healthPath string, reusePort bool, exp *exporter.UnboundExporter) error {
	prometheus.MustRegister(exp)
	prometheus.MustRegister(version.NewCollector("unbound_exporter"))

	// Deliberately use our own mux to add routes rather than relying on the
	// global variable created by http.DefaultServeMux
	mux := http.NewServeMux()
	mux.Handle(metricsPath, promhttp.Handler())
	mux.HandleFunc(healthPath, func(w http.ResponseWriter, req *http.Request) {
		if exp.UnboundUp() {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("sad"))
		}
	})

	renderedHomePage := homePageText(metricsPath, healthPath)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(renderedHomePage)
	})

	lc := net.ListenConfig{
		Control: func(network, address string, c syscall.RawConn) error {
			var operr error
			fn := func(s uintptr) {
				if reusePort {
					operr = unix.SetsockoptInt(int(s), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
				}
			}
			err := c.Control(fn)
			if err != nil {
				return err
			}
			return operr
		},
	}
	l, err := lc.Listen(context.Background(), "tcp", listenAddress)
	if err != nil {
		return err
	}
	return http.Serve(l, mux)
}
