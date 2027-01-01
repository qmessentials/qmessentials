package clients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/configuration"
)

// ConfigurationClient reads product configuration from the configuration service.
type ConfigurationClient interface {
	// GetProductMetadata returns a product's serial-number metadata
	// definitions, or ErrProductNotFound.
	GetProductMetadata(ctx context.Context, partNumber string) (*models.ProductMetadata, error)
	// GetProductTestConfigurations returns a product's active test
	// configurations in execution order, or ErrProductNotFound.
	GetProductTestConfigurations(ctx context.Context, partNumber string) ([]configuration.ProductTestConfiguration, error)
}

// VoidReasonClient reads the reasons a sample may be voided for.
type VoidReasonClient interface {
	// GetVoidReasons returns the active reasons.
	GetVoidReasons(ctx context.Context) ([]string, error)
}

// ErrProductNotFound means the configuration service has no such product.
var ErrProductNotFound = errors.New("product not found")

// ConfigurationClientHTTP is a ConfigurationClient over the configuration
// service's internal HTTP API.
type ConfigurationClientHTTP struct {
	client          *http.Client
	baseURL         string
	apiSharedSecret string
}

// NewConfigurationClientHTTP returns a client for the service at baseURL.
func NewConfigurationClientHTTP(client *http.Client, baseURL string, apiSharedSecret string) *ConfigurationClientHTTP {
	return &ConfigurationClientHTTP{
		client:          client,
		baseURL:         strings.TrimRight(baseURL, "/"),
		apiSharedSecret: apiSharedSecret,
	}
}

// GetProductMetadata implements ConfigurationClient.
func (c *ConfigurationClientHTTP) GetProductMetadata(ctx context.Context,
	partNumber string) (*models.ProductMetadata, error) {
	var metadata models.ProductMetadata
	if err := c.getProductResource(ctx, partNumber, "metadata", &metadata); err != nil {
		return nil, err
	}
	return &metadata, nil
}

// GetProductTestConfigurations implements ConfigurationClient.
func (c *ConfigurationClientHTTP) GetProductTestConfigurations(ctx context.Context,
	partNumber string) ([]configuration.ProductTestConfiguration, error) {
	var configurations []configuration.ProductTestConfiguration
	if err := c.getProductResource(ctx, partNumber, "test-configurations", &configurations); err != nil {
		return nil, err
	}
	return configurations, nil
}

func (c *ConfigurationClientHTTP) getProductResource(ctx context.Context, partNumber, resource string, target any) error {
	requestURL := fmt.Sprintf("%s/products/%s/%s", c.baseURL, url.PathEscape(partNumber), resource)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return fmt.Errorf("create product %s request: %w", resource, err)
	}
	request.Header.Set("X-Internal-Token", c.apiSharedSecret)

	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("get product %s: %w", resource, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return ErrProductNotFound
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("get product %s: unexpected status %s", resource, response.Status)
	}
	if err = json.NewDecoder(response.Body).Decode(target); err != nil {
		return fmt.Errorf("decode product %s: %w", resource, err)
	}
	return nil
}

// GetVoidReasons implements VoidReasonClient.
func (c *ConfigurationClientHTTP) GetVoidReasons(ctx context.Context) ([]string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/void-reasons", nil)
	if err != nil {
		return nil, fmt.Errorf("create void reasons request: %w", err)
	}
	request.Header.Set("X-Internal-Token", c.apiSharedSecret)
	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("get void reasons: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get void reasons: unexpected status %s", response.Status)
	}
	var reasons []string
	if err = json.NewDecoder(response.Body).Decode(&reasons); err != nil {
		return nil, fmt.Errorf("decode void reasons: %w", err)
	}
	return reasons, nil
}
