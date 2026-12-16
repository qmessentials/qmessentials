package services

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

type ConfigurationService interface {
	GetProductMetadata(ctx context.Context, partNumber string) (*models.ProductMetadata, error)
	GetProductTestConfigurations(ctx context.Context, partNumber string) ([]configuration.ProductTestConfiguration, error)
}

var ErrProductNotFound = errors.New("product not found")

type ConfigurationServiceHTTP struct {
	client          *http.Client
	baseURL         string
	apiSharedSecret string
}

func NewConfigurationServiceHTTP(client *http.Client, baseURL string, apiSharedSecret string) *ConfigurationServiceHTTP {
	return &ConfigurationServiceHTTP{
		client:          client,
		baseURL:         strings.TrimRight(baseURL, "/"),
		apiSharedSecret: apiSharedSecret,
	}
}

func (s *ConfigurationServiceHTTP) GetProductMetadata(ctx context.Context, partNumber string) (*models.ProductMetadata, error) {
	var metadata models.ProductMetadata
	if err := s.getProductResource(ctx, partNumber, "metadata", &metadata); err != nil {
		return nil, err
	}
	return &metadata, nil
}

func (s *ConfigurationServiceHTTP) GetProductTestConfigurations(ctx context.Context,
	partNumber string) ([]configuration.ProductTestConfiguration, error) {
	var configurations []configuration.ProductTestConfiguration
	if err := s.getProductResource(ctx, partNumber, "test-configurations", &configurations); err != nil {
		return nil, err
	}
	return configurations, nil
}

func (s *ConfigurationServiceHTTP) getProductResource(ctx context.Context, partNumber, resource string, target any) error {
	requestURL := fmt.Sprintf("%s/products/%s/%s", s.baseURL, url.PathEscape(partNumber), resource)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return fmt.Errorf("create product %s request: %w", resource, err)
	}
	request.Header.Set("X-Internal-Token", s.apiSharedSecret)

	response, err := s.client.Do(request)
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
