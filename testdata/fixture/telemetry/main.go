package main

import (
	"io"
	"log/slog"
	"net/http"

	apache "github.com/apache/cassandra-gocql-driver/v2"
	"github.com/gocql/gocql"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	zerolog "github.com/rs/zerolog/log"
	"github.com/sirupsen/logrus"
	"go.uber.org/zap"
)

var handled = prometheus.NewCounter(prometheus.CounterOpts{Name: "fixture_requests_total"})

func main() {
	prometheus.MustRegister(handled)
	session, err := gocql.NewCluster("fixture-secret-host").CreateSession()
	if err != nil {
		return
	}
	defer session.Close()
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /items", handler{session}.get)
	mux.HandleFunc("GET /apache", apacheItems)
	_ = http.ListenAndServe(":8080", mux)
}

func apacheItems(w http.ResponseWriter, r *http.Request) {
	session, err := apache.NewCluster("fixture-secret-apache-host").CreateSession()
	if err != nil {
		return
	}
	defer session.Close()
	batch := session.Batch(apache.LoggedBatch)
	batch.Query("INSERT INTO fixture.items (id) VALUES (?)", "fixture-secret-value")
	if err := batch.ExecContext(r.Context()); err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
}

type handler struct {
	session *gocql.Session
}

func (h handler) get(w http.ResponseWriter, r *http.Request) {
	handled.Inc()
	slog.InfoContext(r.Context(), "fixture-secret-log")
	slog.New(slog.NewTextHandler(io.Discard, nil)).Warn("fixture-secret-log")
	zap.NewNop().Sugar().Infow("fixture-secret-log")
	zerolog.Info().Str("key", "fixture-secret-value").Msg("fixture-secret-log")
	logrus.WithField("key", "fixture-secret-value").Debugf("fixture-secret-log")
	var value string
	_ = h.session.Query("SELECT fixture_secret_query FROM fixture.items").WithContext(r.Context()).Scan(&value)
	_, _ = io.WriteString(w, value)
}
