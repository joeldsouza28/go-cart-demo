package main

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/metric"
	metric_sdk "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"google.golang.org/grpc/credentials"
)

var (
	errorCounter  metric.Int64Counter
	cartItemGauge metric.Int64Gauge
	latencyHist   metric.Float64Histogram
)

func newResource(resource_name string, resource_version string) (*resource.Resource, error) {
	return resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(resource_name),
			semconv.ServiceVersion(resource_version),
		),
	)
}

func newMeterProvider(res *resource.Resource, exporter *otlpmetricgrpc.Exporter) (*metric_sdk.MeterProvider, error) {

	meterProvider := metric_sdk.NewMeterProvider(
		metric_sdk.WithResource(res),
		metric_sdk.WithReader(metric_sdk.NewPeriodicReader(exporter,
			// Default is 1m. Set to 3s for demonstrative purposes.
			metric_sdk.WithInterval(3*time.Second))),
	)
	return meterProvider, nil
}

func createExporter(ctx context.Context, endpoint string, apiKey string) (*otlpmetricgrpc.Exporter, error) {

	exporter, err := otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpoint(endpoint), otlpmetricgrpc.WithHeaders(map[string]string{
		"signoz-ingestion-key": apiKey,
	}), otlpmetricgrpc.WithTLSCredentials(credentials.NewClientTLSFromCert(nil, "")))

	if err != nil {
		log.Fatalf("failed to create exporter: %v", err)
		return nil, err
	}

	return exporter, nil
}

func initMeter(ctx context.Context) func(context.Context) error {
	endpoint := "ingest.in.signoz.cloud:443"
	apiKey := "uJ6onCHKp2ua2xkDGSJB5C6dzO4j4R4XnqW0"

	exporter, err := createExporter(ctx, endpoint, apiKey)

	if err != nil {
		panic(err)
	}

	res, err := newResource("go-cart-demo", "0.1.0")
	if err != nil {
		panic(err)
	}

	// Create a meter provider.
	// You can pass this instance directly to your instrumented code if it
	// accepts a MeterProvider instance.
	meterProvider, err := newMeterProvider(res, exporter)
	if err != nil {
		panic(err)
	}

	otel.SetMeterProvider(meterProvider)

	return meterProvider.Shutdown
}

func main() {
	ctx := context.Background()
	shutdown := initMeter(ctx)
	defer shutdown(ctx)

	meter := otel.Meter("go-cart-demo")

	errorCounter, err := meter.Int64Counter("requests_errors", metric.WithDescription("Number of error requests"), metric.WithUnit("errors"))
	if err != nil {
		log.Fatal(err)
	}

	latencyHist, err := meter.Float64Histogram("requests_latency", metric.WithDescription("Request latency in ms"), metric.WithUnit("ms"))
	if err != nil {
		log.Fatal(err)
	}

	cartItemGauge, err := meter.Int64Gauge("cart_items", metric.WithDescription("Number of items in cart"), metric.WithUnit("items"))
	if err != nil {
		log.Fatal(err)
	}

	http.HandleFunc("/checkout", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		cartSize := rand.Intn(10)

		cartItemGauge.Record(ctx, int64(cartSize))

		if rand.Intn(5) == 0 {
			errorCounter.Add(ctx, 1)
			http.Error(w, "checkout failed", http.StatusInternalServerError)
			return
		}

		latency := time.Since(start).Milliseconds()
		latencyHist.Record(ctx, float64(latency), metric.WithAttributes(semconv.HTTPRequestHeader("url")))
		fmt.Fprintf(w, "Checkout success! Items in cart: %d\n", cartSize)

	})

	fmt.Println("🚀 Server running at :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
