// Package rpcfixture models the relevant parts of generated gRPC code.
package rpcfixture

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
)

type Catalog interface {
	Lookup(context.Context) error
	Watch(grpc.ServerStream) error
}

type Primary struct{}

func (*Primary) Lookup(context.Context) error { return nil }
func (*Primary) Watch(grpc.ServerStream) error {
	slog.Info("primary")
	return nil
}

type Alternative struct{}

func (*Alternative) Lookup(context.Context) error { return nil }
func (*Alternative) Watch(grpc.ServerStream) error {
	slog.Warn("alternative")
	return nil
}

// Register is the shape emitted by protoc-gen-go-grpc. Only Primary is wired here.
func Register(registrar grpc.ServiceRegistrar, server Catalog) {
	registrar.RegisterService(&catalog, server)
}

func RegisterShared(registrar grpc.ServiceRegistrar, server Catalog) {
	registrar.RegisterService(&shared, server)
}

func Wire(s *grpc.Server) {
	Register(s, &Primary{})
	// Older generators use *grpc.Server and a direct registration has no wrapper.
	(*grpc.Server).RegisterService(s, &direct, &Primary{})
	s.RegisterService(&grpc.ServiceDesc{
		ServiceName: "fixture.Inline",
		HandlerType: (*Catalog)(nil),
		Streams:     []grpc.StreamDesc{{StreamName: "Watch", Handler: inlineWatch}},
	}, &Primary{})
	// Two concrete registrations resolve to both actual types.
	s.RegisterService(&shared, &Primary{})
	s.RegisterService(&shared, &Alternative{})
}

func CallWatch(ctx context.Context, conn grpc.ClientConnInterface) {
	_, _ = conn.NewStream(ctx, &catalog.Streams[0], "/fixture.Dispatch/Watch")
}

func WireUnknown(s *grpc.Server, server Catalog) {
	s.RegisterService(&unknown, &Primary{})
	s.RegisterService(&unknown, server)
}

func WireMutable(s *grpc.Server) {
	// A descriptor that escapes can be changed before it is registered.
	edit(&mutable)
	s.RegisterService(&mutable, &Primary{})
}

func edit(d *grpc.ServiceDesc) { d.Methods[0].Handler = foreignLookup }

func WireReassigned(s *grpc.Server) { s.RegisterService(&reassigned, &Primary{}) }

var catalog = grpc.ServiceDesc{
	ServiceName: "fixture.Dispatch",
	HandlerType: (*Catalog)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Lookup", Handler: lookup}},
	Streams:     []grpc.StreamDesc{{StreamName: "Watch", Handler: watch}},
}

var direct = grpc.ServiceDesc{
	ServiceName: "fixture.Direct",
	HandlerType: (*Catalog)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Lookup", Handler: directLookup}},
}

var shared = grpc.ServiceDesc{
	ServiceName: "fixture.Shared",
	HandlerType: (*Catalog)(nil),
	Streams:     []grpc.StreamDesc{{StreamName: "Watch", Handler: sharedWatch}},
}

var unknown = grpc.ServiceDesc{
	ServiceName: "fixture.Unknown",
	HandlerType: (*Catalog)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Lookup", Handler: unknownLookup}},
}

var mutable = grpc.ServiceDesc{
	ServiceName: "fixture.Mutable",
	HandlerType: (*Catalog)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Lookup", Handler: mutableLookup}},
}

var reassigned = grpc.ServiceDesc{
	ServiceName: "fixture.Reassigned",
	HandlerType: (*Catalog)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Lookup", Handler: reassignedLookup}},
}

func lookup(server any, ctx context.Context, _ func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	if interceptor == nil {
		return nil, server.(Catalog).Lookup(ctx)
	}
	handler := func(ctx context.Context, _ any) (any, error) {
		return nil, server.(Catalog).Lookup(ctx)
	}
	return interceptor(ctx, nil, &grpc.UnaryServerInfo{Server: server}, handler)
}

func watch(server any, stream grpc.ServerStream) error {
	return server.(Catalog).Watch(stream)
}

func inlineWatch(server any, stream grpc.ServerStream) error {
	return server.(Catalog).Watch(stream)
}

func sharedWatch(server any, stream grpc.ServerStream) error {
	slog.Debug("stream started")
	if hook, ok := selectServer().(streamHook); ok {
		hook.OnWatch()
	}
	return server.(Catalog).Watch(stream)
}

type streamHook interface{ OnWatch() }
type loggingHook struct{}

func (loggingHook) OnWatch() { slog.Error("stream hook") }

func directLookup(server any, ctx context.Context, _ func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	return nil, server.(Catalog).Lookup(ctx)
}

func unknownLookup(server any, ctx context.Context, _ func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	return nil, server.(Catalog).Lookup(ctx)
}

func mutableLookup(server any, ctx context.Context, _ func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	return nil, server.(Catalog).Lookup(ctx)
}

func reassignedLookup(server any, ctx context.Context, _ func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	server = selectServer()
	return nil, server.(Catalog).Lookup(ctx)
}

// Model an opaque source without giving VTA a concrete type to infer.
func selectServer() any { return context.Background().Value("server") }

func foreignLookup(_ any, _ context.Context, _ func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	return nil, nil
}
