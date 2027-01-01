package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/clients"
	"github.com/qmessentials/qmessentials/intake/consumers"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/repositories"
	"github.com/qmessentials/qmessentials/intake/routers"
	"github.com/qmessentials/qmessentials/intake/services"
)

// main wires Intake together and serves it.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	port, ok := os.LookupEnv("PORT")
	if !ok {
		port = "8082"
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	dsn := fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=disable",
		mustGetEnv("DB_USER"),
		mustGetEnv("DB_PASSWORD"),
		mustGetEnv("DB_HOST"),
		mustGetEnv("DB_PORT"),
		mustGetEnv("DB_NAME"),
	)

	db, closeDB, err := connectDB(ctx, dsn)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer closeDB()
	slog.Info("successfully connected to database")

	keys := digest.ParseKeys(os.Getenv)
	slog.Info("result digests", "keyed", keys.Keyed())
	sampleRepo := repositories.NewSampleRepositoryPG(db, keys)
	if err = sampleRepo.EstablishDigests(ctx); err != nil {
		slog.Error("could not give existing samples digests", "error", err)
		os.Exit(1)
	}
	testResultRepo := repositories.NewTestResultRepositoryPG(db, keys)
	if err = testResultRepo.EstablishBaseline(ctx); err != nil {
		slog.Error("result chain baseline needs attention", "error", err)
	}
	integrity, err := services.NewIntegrityService(testResultRepo, services.IntegrityPolicyFromEnv())
	if err != nil {
		slog.Error("invalid integrity policy", "error", err)
		os.Exit(1)
	}
	if err = integrity.Scan(ctx); err != nil {
		slog.Error("result chain startup scan could not complete", "error", err)
		os.Exit(1)
	}
	testResultRepo.SetBrokenHeadPolicy(func(ctx context.Context, serialNumber string) error {
		if err := integrity.Scan(ctx); err != nil {
			return err
		}
		return integrity.CheckEntry(serialNumber)
	})
	go integrity.Run(ctx)

	streamSettings, err := messaging.ParseStreamSettings(os.Getenv)
	if err != nil {
		slog.Error("invalid stream settings", "error", err)
		os.Exit(1)
	}

	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		natsURL = nats.DefaultURL
	}
	nc, closeNATS, err := connectNATS(natsURL)
	if err != nil {
		slog.Error("failed to connect to NATS", "error", err)
		os.Exit(1)
	}
	defer closeNATS()
	if nc.IsConnected() {
		slog.Info("successfully connected to NATS", "url", natsURL)
	} else {
		slog.Warn("waiting for NATS", "url", natsURL)
	}

	js, err := jetstream.New(nc)
	if err != nil {
		slog.Error("failed to create JetStream client", "error", err)
		os.Exit(1)
	}

	streams := messaging.NewStreams(js, streamSettings)
	publisher := messaging.NewNatsPublisher(js)
	outcomes := messaging.NewNatsOutcomes(js, publisher)
	outcomes.Prepare = streams.Ensure
	apiSharedSecret := mustGetEnv("API_SHARED_SECRET")
	configurationClient := clients.NewConfigurationClientHTTP(&http.Client{Timeout: 3 * time.Second},
		mustGetEnv("CONFIG_URL"), apiSharedSecret)

	sampleService := services.NewSampleService(sampleRepo, configurationClient, keys, testResultRepo)
	sampleService.SetIntegrityService(integrity)
	invalidations := services.NewInvalidationPublisher(sampleRepo,
		messaging.InvalidationPublish(publisher, streams.Ensure))
	sampleService.EnableVoiding(configurationClient, invalidations.Wake)
	go invalidations.Run(ctx)
	testResultService := services.NewTestResultService(sampleRepo, testResultRepo, configurationClient,
		messaging.NewNatsSubmissionQueue(publisher), outcomes, keys)
	testResultService.SetIntegrityService(integrity)

	subscriber := messaging.NewNatsSubscriber(js, nc)
	subscriber.Prepare = streams.Ensure
	nc.SetDisconnectErrHandler(func(_ *nats.Conn, err error) { subscriber.Interrupt(err) })
	nc.SetReconnectHandler(func(_ *nats.Conn) { slog.Info("NATS connection restored") })
	testResultConsumer := consumers.NewTestResultConsumer(subscriber, testResultService, outcomes)
	if err = testResultConsumer.Subscribe(ctx); err != nil {
		slog.Error("failed to subscribe to NATS queue", "error", err)
		os.Exit(1)
	}
	go func() {
		if err := <-subscriber.Stalled(); err != nil {
			slog.Error("exiting Intake because consumption could not be restored", "error", err)
			os.Exit(1)
		}
	}()

	r := routers.Setup(sampleService, testResultService, apiSharedSecret, subscriber.Ready, integrity)

	slog.Info("starting server", "port", port)
	if err = r.Run(":" + port); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func connectDB(ctx context.Context, dsn string) (*pgxpool.Pool, func(), error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, nil, err
	}
	return pool, pool.Close, nil
}

func connectNATS(url string) (*nats.Conn, func(), error) {
	nc, err := nats.Connect(url,
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second))
	if err != nil {
		return nil, nil, err
	}
	return nc, nc.Close, nil
}

func mustGetEnv(key string) string {
	value, ok := os.LookupEnv(key)
	if !ok {
		slog.Error("missing environment variable", "key", key)
		os.Exit(1)
	}
	return value
}
