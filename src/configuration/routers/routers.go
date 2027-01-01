package routers

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/configuration/middleware"
	"github.com/qmessentials/qmessentials/configuration/repositories"
)

func Setup(productRepo repositories.ProductRepository, voidReasons repositories.VoidReasonRepository,
	apiSharedSecret string) *gin.Engine {
	r := gin.New()
	r.Use(middleware.Logging())
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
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

	// Intake reads this without a user, and the browser reads it for its form.
	internal.GET("/void-reasons", func(c *gin.Context) {
		reasons, err := voidReasons.ListActiveVoidReasons(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch void reasons"})
			return
		}
		c.JSON(http.StatusOK, reasons)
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

	registerProductEditing(authorized, productRepo)

	return r
}
