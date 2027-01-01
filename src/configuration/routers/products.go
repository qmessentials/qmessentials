package routers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/configuration/middleware"
	"github.com/qmessentials/qmessentials/configuration/models"
	"github.com/qmessentials/qmessentials/configuration/repositories"
	"github.com/qmessentials/qmessentials/configuration/serialparser"
)

const qualityManagerRole = "Quality Manager"

// registerProductEditing adds the routes with which a Quality Manager edits
// products.
func registerProductEditing(r gin.IRouter, products repositories.ProductRepository) {
	editing := r.Group("/", middleware.RequireRole(qualityManagerRole))
	editing.GET("/products/:partNumber/parser", getParser(products))
	editing.PUT("/products/:partNumber", updateProduct(products))
	editing.POST("/parser-tests", testParser)
}

func getParser(products repositories.ProductRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		metadata, err := products.GetMetadataByPartNumber(c.Request.Context(), c.Param("partNumber"))
		switch {
		case errors.Is(err, sql.ErrNoRows):
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "Product not found"})
		case err != nil:
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch the parser"})
		case metadata.MetadataType == nil:
			c.JSON(http.StatusOK, gin.H{"parser": nil})
		default:
			c.JSON(http.StatusOK, gin.H{"parser": models.Parser{Type: *metadata.MetadataType,
				Selector: *metadata.MetadataSelector, Schema: metadata.MetadataSchema}})
		}
	}
}

func updateProduct(products repositories.ProductRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			ProductName string         `json:"productName"`
			Parser      *models.Parser `json:"parser"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "The request is not valid JSON"})
			return
		}
		name := strings.TrimSpace(input.ProductName)
		if name == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "A product name is required"})
			return
		}
		if input.Parser != nil {
			if input.Parser.Type != "regex" {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "The parser type must be regex"})
				return
			}
			if _, err := serialparser.NewRegex(input.Parser.Selector, input.Parser.Schema); err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
		}
		err := products.UpdateProduct(c.Request.Context(), c.Param("partNumber"), name, input.Parser)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "Product not found"})
		case err != nil:
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to save the product"})
		default:
			c.Status(http.StatusNoContent)
		}
	}
}

// testParser tries a parser, which need not be saved, on a sample serial number.
func testParser(c *gin.Context) {
	var input struct {
		Selector     string          `json:"selector"`
		Schema       json.RawMessage `json:"schema"`
		SerialNumber string          `json:"serialNumber"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "The request is not valid JSON"})
		return
	}
	parser, err := serialparser.NewRegex(input.Selector, input.Schema)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"valid": false, "error": err.Error()})
		return
	}
	metadata, err := parser.Parse(strings.TrimSpace(input.SerialNumber))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"valid": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"valid": true, "metadata": metadata})
}
