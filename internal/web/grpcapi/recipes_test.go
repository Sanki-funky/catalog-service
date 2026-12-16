package grpcapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	catalogv1 "github.com/Sanki-funky/catalog-service/api/proto/catalog/v1"
	"github.com/Sanki-funky/catalog-service/internal/domain"
	"github.com/Sanki-funky/catalog-service/internal/usecase"
)

var (
	tenantA    = uuid.MustParse("0193f3c2-1111-7000-8000-00000000000a")
	tenantB    = uuid.MustParse("0193f3c2-1111-7000-8000-00000000000b")
	cappuccino = uuid.MustParse("0193f3c2-3333-7000-8000-000000000001")
	coffee     = uuid.MustParse("0193f3c2-2222-7000-8000-000000000001")
	milk       = uuid.MustParse("0193f3c2-2222-7000-8000-000000000002")
	createdAt  = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
)

// memoryRecipes is an in-memory usecase.RecipeRepository: tenant A has a
// cappuccino with recipe versions 1 (150 ml milk) and 2 (200 ml milk).
type memoryRecipes struct {
	err error // returned by every call when set
}

func (m *memoryRecipes) Create(context.Context, domain.Recipe) (domain.Recipe, error) {
	return domain.Recipe{}, errors.New("not used")
}

func (m *memoryRecipes) Get(_ context.Context, tenantID, productID uuid.UUID, version int) (domain.Recipe, error) {
	if m.err != nil {
		return domain.Recipe{}, m.err
	}
	if tenantID != tenantA || productID != cappuccino {
		return domain.Recipe{}, domain.ErrProductNotFound
	}
	if version == 0 {
		version = 2
	}
	milkPerCup := map[int]int{1: 150, 2: 200}[version]
	if milkPerCup == 0 {
		return domain.Recipe{}, domain.ErrRecipeNotFound
	}
	return domain.Recipe{
		ID:        uuid.MustParse("0193f3c2-4444-7000-8000-000000000001"),
		TenantID:  tenantA,
		ProductID: cappuccino,
		Version:   version,
		Lines: []domain.RecipeLine{
			{IngredientID: coffee, Quantity: 18, IngredientName: "Coffee beans", Unit: domain.Grams},
			{IngredientID: milk, Quantity: milkPerCup, IngredientName: "Milk", Unit: domain.Millilitres},
		},
		CreatedAt: createdAt,
	}, nil
}

type testServer struct {
	conn   *grpc.ClientConn
	repo   *memoryRecipes
	logs   *bytes.Buffer
	stop   context.CancelFunc
	done   chan error
	client catalogv1.RecipeServiceClient
}

// startServer runs the real gRPC server on an in-memory connection, so the
// tests go through the same interceptors and encoding as production calls.
func startServer(t *testing.T) *testServer {
	t.Helper()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	repo := &memoryRecipes{}
	server := NewServer(logger, usecase.NewRecipes(repo))

	listener := bufconn.Listen(1 << 20)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, listener, time.Second) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	ts := &testServer{conn: conn, repo: repo, logs: logs, stop: stop, done: done, client: catalogv1.NewRecipeServiceClient(conn)}
	t.Cleanup(func() {
		_ = conn.Close()
		stop()
		<-done
	})
	return ts
}

func asTenant(id string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), TenantKey, id)
}

func TestGetRecipeReturnsTheAskedVersion(t *testing.T) {
	s := startServer(t)
	resp, err := s.client.GetRecipe(asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	recipe := resp.GetRecipe()
	if recipe.GetProductId() != cappuccino.String() || recipe.GetVersion() != 1 || len(recipe.GetLines()) != 2 {
		t.Fatalf("recipe = %v", recipe)
	}
	if !recipe.GetCreatedAt().AsTime().Equal(createdAt) {
		t.Errorf("created_at = %v, want %v", recipe.GetCreatedAt().AsTime(), createdAt)
	}
	got := recipe.GetLines()[1]
	if got.GetIngredientId() != milk.String() || got.GetQuantity() != 150 || got.GetUnit() != "ml" || got.GetIngredientName() != "Milk" {
		t.Errorf("milk line = %v, want 150 ml milk", got)
	}
}

func TestGetRecipeVersionZeroIsTheLatest(t *testing.T) {
	s := startServer(t)
	resp, err := s.client.GetRecipe(asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String()})
	if err != nil || resp.GetRecipe().GetVersion() != 2 {
		t.Errorf("got %v, %v; want version 2", resp, err)
	}
}

func TestGetRecipeErrors(t *testing.T) {
	tests := []struct {
		name    string
		ctx     context.Context
		req     *catalogv1.GetRecipeRequest
		repoErr error
		want    codes.Code
		detail  string
	}{
		{"no tenant", context.Background(), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1}, nil, codes.InvalidArgument, "is required"},
		{"tenant not a UUID", asTenant("tenant-a"), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1}, nil, codes.InvalidArgument, "must be a UUID"},
		{"product not a UUID", asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: "cappuccino", Version: 1}, nil, codes.InvalidArgument, "product_id"},
		{"negative version", asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: -1}, nil, codes.InvalidArgument, "version"},
		{"unknown version", asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 9}, nil, codes.NotFound, "recipe not found"},
		{"unknown product", asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: uuid.NewString(), Version: 1}, nil, codes.NotFound, "product not found"},
		// Another tenant can't read tenant A's recipe.
		{"other tenant", asTenant(tenantB.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1}, nil, codes.NotFound, "product not found"},
		{"database down", asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1}, errors.New("connection to 10.0.0.7 refused"), codes.Unavailable, "try again later"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := startServer(t)
			s.repo.err = test.repoErr
			_, err := s.client.GetRecipe(test.ctx, test.req)
			st := status.Convert(err)
			if st.Code() != test.want || !strings.Contains(st.Message(), test.detail) {
				t.Errorf("got %v %q, want %v containing %q", st.Code(), st.Message(), test.want, test.detail)
			}
			if strings.Contains(st.Message(), "10.0.0.7") {
				t.Error("the status shows the internal error")
			}
		})
	}
}

func TestUnexpectedErrorsAreLogged(t *testing.T) {
	s := startServer(t)
	s.repo.err = errors.New("connection to 10.0.0.7 refused")
	_, _ = s.client.GetRecipe(asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1})
	if !strings.Contains(s.logs.String(), "10.0.0.7") {
		t.Error("the internal error was not logged")
	}
}

func TestCallsAreLogged(t *testing.T) {
	s := startServer(t)
	_, _ = s.client.GetRecipe(asTenant(tenantA.String()), &catalogv1.GetRecipeRequest{ProductId: cappuccino.String(), Version: 1})
	for _, want := range []string{`"msg":"grpc call"`, `"method":"/sank.catalog.v1.RecipeService/GetRecipe"`, `"code":"OK"`} {
		if !strings.Contains(s.logs.String(), want) {
			t.Errorf("log %s is missing %s", s.logs.String(), want)
		}
	}
}

// The health service needs no tenant, and turns NOT_SERVING on shutdown.
func TestHealth(t *testing.T) {
	s := startServer(t)
	resp, err := healthpb.NewHealthClient(s.conn).Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Errorf("got %v, %v; want SERVING", resp, err)
	}
}

func TestServeStopsWhenTheContextEnds(t *testing.T) {
	s := startServer(t)
	s.stop()
	select {
	case err := <-s.done:
		if err != nil {
			t.Errorf("Serve returned %v", err)
		}
		s.done <- nil // for the cleanup
	case <-time.After(3 * time.Second):
		t.Fatal("Serve didn't stop")
	}
}
