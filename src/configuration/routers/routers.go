package routers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/configuration/middleware"
	"github.com/qmessentials/qmessentials/configuration/repositories"
)

func Setup(productRepo repositories.ProductRepository, apiSharedSecret string, ping func(context.Context) error) *gin.Engine {
	r := gin.New()
	r.Use(middleware.Logging())
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		if err := ping(c.Request.Context()); err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "DOWN"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "UP"})
	})

	internal := r.Group("/")
	internal.Use(middleware.SharedSecret(apiSharedSecret))
	internal.GET("/products/:partNumber/metadata", func(c *gin.Context) {
		metadata, err := productRepo.GetMetadataByPartNumber(c.Request.Context(), c.Param("partNumber"))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "Product not found"})
				return
			}
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch product metadata"})
			return
		}
		c.JSON(http.StatusOK, metadata)
	})

	internal.GET("/products/:partNumber/test-configurations", func(c *gin.Context) {
		configurations, err := productRepo.ListActiveTestConfigurations(c.Request.Context(), c.Param("partNumber"))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "Product not found"})
				return
			}
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch test configurations"})
			return
		}
		c.JSON(http.StatusOK, configurations)
	})

	authorized := internal.Group("/")
	authorized.Use(middleware.AuthenticatedUser())
	authorized.GET("/products", func(c *gin.Context) {
		activeOnly := true
		if raw, present := c.GetQuery("activeOnly"); present {
			var err error
			activeOnly, err = strconv.ParseBool(raw)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "activeOnly must be a boolean"})
				return
			}
		}
		products, err := productRepo.ListProducts(c.Request.Context(), activeOnly)
		if err != nil {
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch products"})
			return
		}
		c.JSON(http.StatusOK, products)
	})
	authorized.GET("/products/:partNumber", func(c *gin.Context) {
		product, err := productRepo.GetByPartNumber(c.Request.Context(), c.Param("partNumber"))
		if err != nil {
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch product"})
			return
		}
		c.JSON(http.StatusOK, product)
	})

	return r
}
