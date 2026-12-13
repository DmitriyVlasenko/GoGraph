package main

import (
	"context"
	"net/http"
	"os"

	"connectrpc.com/connect"
	"github.com/getsentry/sentry-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"
)

const procedure = "/fixture.Catalog/Lookup"

var catalog = grpc.ServiceDesc{
	ServiceName: "fixture.Catalog",
	Methods:     []grpc.MethodDesc{{MethodName: "Lookup"}},
	Streams:     []grpc.StreamDesc{{StreamName: "Watch", ServerStreams: true}},
}

func main() {
	if exporter, err := otlptracehttp.New(context.Background()); err == nil {
		otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter)))
	}
	_ = sentry.Init(sentry.ClientOptions{Dsn: "fixture-private-dsn"})
	server := grpc.NewServer()
	registerCatalog(server)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lookup", lookup)
	mux.HandleFunc("GET /objects", objects)
	mux.HandleFunc("GET /jobs", jobs)
	mux.HandleFunc("GET /search", search)
	mux.Handle(procedure, connect.NewUnaryHandler(procedure, connectLookup))
	_ = http.ListenAndServe(":8080", mux)
}

func registerCatalog(server grpc.ServiceRegistrar) {
	server.RegisterService(&catalog, nil)
}

func lookup(w http.ResponseWriter, r *http.Request) {
	ctx, span := otel.Tracer("fixture-private-tracer").Start(r.Context(), "fixture-private-span")
	defer span.End()
	conn, err := grpc.NewClient("fixture-private-target")
	if err != nil {
		sentry.CaptureException(err)
		return
	}
	defer conn.Close()
	if err := conn.Invoke(ctx, procedure, &emptypb.Empty{}, &emptypb.Empty{}); err != nil {
		span.RecordError(err)
		sentry.CaptureException(err)
	}
	var generatedStyle grpc.ClientConnInterface = conn
	_, _ = generatedStyle.NewStream(ctx, &catalog.Streams[0], "/fixture.Catalog/Watch")
	baseURL := os.Getenv("FIXTURE_BASE_URL")
	client := connect.NewClient[emptypb.Empty, emptypb.Empty](http.DefaultClient, baseURL+procedure)
	_, _ = client.CallUnary(ctx, connect.NewRequest(&emptypb.Empty{}))
	w.WriteHeader(http.StatusNoContent)
}

func connectLookup(_ context.Context, _ *connect.Request[emptypb.Empty]) (*connect.Response[emptypb.Empty], error) {
	return connect.NewResponse(&emptypb.Empty{}), nil
}
