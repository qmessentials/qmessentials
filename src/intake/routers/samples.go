package routers

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/intake/services"
)

func listSamples(samples *services.SampleService) gin.HandlerFunc {
	return func(c *gin.Context) {
		list, err := samples.List(c.Request.Context())
		if err != nil {
			fail(c, http.StatusInternalServerError, err, "Failed to fetch samples")
			return
		}
		slog.Info("fetched samples", "count", len(list))
		c.JSON(http.StatusOK, list)
	}
}

func getSample(samples *services.SampleService) gin.HandlerFunc {
	return func(c *gin.Context) {
		sample, err := samples.Get(c.Request.Context(), c.Param("serialNumber"))
		switch {
		case errors.Is(err, services.ErrSampleNotFound):
			abort(c, http.StatusNotFound, "Sample not found")
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Failed to fetch sample")
		default:
			c.JSON(http.StatusOK, sample)
		}
	}
}

func registerSample(samples *services.SampleService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			SerialNumber string `json:"serialNumber"`
			PartNumber   string `json:"partNumber"`
		}
		// An unreadable body leaves fields empty, which the service rejects
		// after it has checked permission.
		if err := c.ShouldBindJSON(&input); err != nil {
			input.SerialNumber, input.PartNumber = "", ""
		}
		sample, err := samples.Register(c.Request.Context(), currentUser(c), input.SerialNumber, input.PartNumber)
		switch {
		case errors.Is(err, services.ErrForbidden):
			abort(c, http.StatusForbidden, "Technician permission required")
		case errors.Is(err, services.ErrInvalidSample):
			abort(c, http.StatusBadRequest, "Serial number and product are required")
		case errors.Is(err, services.ErrUnknownProduct):
			abort(c, http.StatusBadRequest, "Product does not exist")
		case errors.Is(err, services.ErrProductUnverified):
			fail(c, http.StatusBadGateway, err, "Could not validate product")
		case errors.Is(err, services.ErrDuplicateSerial):
			abort(c, http.StatusConflict, "Serial number already exists")
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Could not create sample")
		default:
			c.JSON(http.StatusCreated, sample)
		}
	}
}

func changeSampleStatus(samples *services.SampleService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			Status string `json:"status"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			abort(c, http.StatusBadRequest, "Status is required")
			return
		}
		sample, err := samples.ChangeStatus(c.Request.Context(), currentUser(c), c.Param("serialNumber"), input.Status)
		switch {
		case errors.Is(err, services.ErrSampleNotFound):
			abort(c, http.StatusNotFound, "Sample not found")
		case errors.Is(err, services.ErrSampleUnavailable):
			fail(c, http.StatusInternalServerError, err, "Could not fetch sample")
		case errors.Is(err, services.ErrTransitionNotAllowed):
			abort(c, http.StatusConflict, "Status transition is not allowed for this user")
		case errors.Is(err, services.ErrTransitionConflict):
			abort(c, http.StatusConflict, "Sample status changed; refresh and retry")
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Could not update sample")
		default:
			c.JSON(http.StatusOK, sample)
		}
	}
}
