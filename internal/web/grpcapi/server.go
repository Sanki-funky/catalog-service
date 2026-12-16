// Package grpcapi is the gRPC edge of the service, for other services inside
// the cluster: the RecipeService handler, the tenant and logging
// interceptors, the standard health service and the server lifecycle. The
// contract is api/proto/catalog/v1/catalog.proto.
package grpcapi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	catalogv1 "github.com/Sanki-funky/catalog-service/api/proto/catalog/v1"
	"github.com/Sanki-funky/catalog-service/internal/tenant"
	"github.com/Sanki-funky/catalog-service/internal/usecase"
)

// TenantKey is the metadata key that carries the tenant, the gRPC
// counterpart of the REST API's X-Tenant-ID header. Metadata keys are
// lowercase.
const TenantKey = "x-tenant-id"

// Server is catalog's gRPC server.
type Server struct {
	grpc   *grpc.Server
	health *health.Server
	logger *slog.Logger
}

// NewServer registers RecipeService, the health service and reflection.
// Reflection lets tools such as grpcurl list and call the API without the
// .proto file.
func NewServer(logger *slog.Logger, recipes *usecase.Recipes) *Server {
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(
		logCalls(logger),
		requireTenant,
	))
	catalogv1.RegisterRecipeServiceServer(server, &recipeServer{recipes: recipes, logger: logger})

	healthServer := health.NewServer()
	healthpb.RegisterHealthServer(server, healthServer)
	reflection.Register(server)

	return &Server{grpc: server, health: healthServer, logger: logger}
}

// Serve serves gRPC on listener until ctx is cancelled, then stops
// gracefully: calls in progress get shutdownTimeout to finish.
func (s *Server) Serve(ctx context.Context, listener net.Listener, shutdownTimeout time.Duration) error {
	serveErr := make(chan error, 1)
	go func() { serveErr <- s.grpc.Serve(listener) }()
	s.logger.Info("gRPC server started", slog.String("address", listener.Addr().String()))

	select {
	case err := <-serveErr:
		return err // the server failed on its own; nothing to shut down
	case <-ctx.Done():
	}

	// Health checks answer NOT_SERVING from now on, so clients stop sending
	// new calls here.
	s.health.Shutdown()
	stopped := make(chan struct{})
	go func() {
		s.grpc.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(shutdownTimeout):
		s.grpc.Stop() // cuts off the calls that are still running
		<-stopped
		s.logger.Warn("gRPC graceful shutdown did not finish in time")
	}
	s.logger.Info("gRPC server stopped")
	return nil
}

// requireTenant works out the call's tenant from the x-tenant-id metadata
// and puts it into the context, like the HTTP middleware of the same name.
// Health and reflection calls don't belong to a tenant.
func requireTenant(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if !isTenantService(info.FullMethod) {
		return handler(ctx, req)
	}
	var raw string
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if values := md.Get(TenantKey); len(values) == 1 {
			raw = values[0]
		}
	}
	if raw == "" {
		return nil, status.Error(codes.InvalidArgument, "the "+TenantKey+" metadata is required")
	}
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 || id == uuid.Nil {
		return nil, status.Error(codes.InvalidArgument, "the "+TenantKey+" metadata must be a UUID")
	}
	return handler(tenant.WithID(ctx, id), req)
}

// isTenantService reports whether the method belongs to catalog's own API,
// rather than to health or reflection.
func isTenantService(fullMethod string) bool {
	return strings.HasPrefix(fullMethod, "/sank.catalog.v1.")
}

// logCalls logs every call with its method, status code and duration.
// Health checks are logged at debug level so probes don't flood the logs.
func logCalls(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		started := time.Now()
		resp, err := handler(ctx, req)
		code := status.Code(err)

		level := slog.LevelInfo
		switch {
		case !isTenantService(info.FullMethod):
			level = slog.LevelDebug
		case code == codes.Internal || code == codes.Unknown:
			level = slog.LevelError
		}
		logger.LogAttrs(ctx, level, "grpc call",
			slog.String("method", info.FullMethod),
			slog.String("code", code.String()),
			slog.Float64("duration_ms", float64(time.Since(started).Microseconds())/1000))
		return resp, err
	}
}

// errContextDone reports whether err only means the caller gave up or the
// deadline passed.
func errContextDone(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
