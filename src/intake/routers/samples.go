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
		case errors.Is(err, services.ErrUnparseable):
			abort(c, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, services.ErrParserUnusable):
			fail(c, http.StatusInternalServerError, err,
				"The product's serial-number parser is not set up correctly")
		case errors.Is(err, services.ErrDuplicateSerial):
			abort(c, http.StatusConflict, "Serial number already exists")
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Could not create sample")
		default:
			c.JSON(http.StatusCreated, sample)
		}
	}
}

// checkSerial says whether a serial number could be registered for a product.
// A serial number that cannot be parsed is an answer, not a failed request.
func checkSerial(samples *services.SampleService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			SerialNumber string `json:"serialNumber"`
			PartNumber   string `json:"partNumber"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			input.SerialNumber, input.PartNumber = "", ""
		}
		metadata, err := samples.CheckSerial(c.Request.Context(), currentUser(c), input.SerialNumber, input.PartNumber)
		switch {
		case errors.Is(err, services.ErrForbidden):
			abort(c, http.StatusForbidden, "Technician permission required")
		case errors.Is(err, services.ErrInvalidSample):
			abort(c, http.StatusBadRequest, "Serial number and product are required")
		case errors.Is(err, services.ErrUnknownProduct):
			abort(c, http.StatusBadRequest, "Product does not exist")
		case errors.Is(err, services.ErrProductUnverified):
			fail(c, http.StatusBadGateway, err, "Could not validate product")
		case errors.Is(err, services.ErrUnparseable):
			c.JSON(http.StatusOK, gin.H{"valid": false, "error": err.Error()})
		case errors.Is(err, services.ErrParserUnusable):
			_ = c.Error(err)
			c.JSON(http.StatusOK, gin.H{"valid": false,
				"error": "The product's serial-number parser is not set up correctly"})
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Could not check the serial number")
		default:
			c.JSON(http.StatusOK, gin.H{"valid": true, "metadata": metadata})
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
		case errors.Is(err, services.ErrSampleIntegrity):
			abort(c, http.StatusConflict, sampleIntegrityMessage)
		case errors.Is(err, services.ErrTransitionConflict):
			abort(c, http.StatusConflict, "Sample status changed; refresh and retry")
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Could not update sample")
		default:
			c.JSON(http.StatusOK, sample)
		}
	}
}

const sampleIntegrityMessage = "The sample failed its integrity check and cannot be changed"

func voidSample(samples *services.SampleService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input struct {
			Reason  string `json:"reason"`
			Comment string `json:"comment"`
		}
		// As with registration, permission is checked before the body matters.
		if err := c.ShouldBindJSON(&input); err != nil {
			input.Reason, input.Comment = "", ""
		}
		sample, err := samples.Void(c.Request.Context(), currentUser(c), c.Param("serialNumber"),
			input.Reason, input.Comment)
		switch {
		case errors.Is(err, services.ErrForbidden):
			abort(c, http.StatusForbidden, "Quality Manager permission required")
		case errors.Is(err, services.ErrInvalidVoidReason):
			abort(c, http.StatusBadRequest, "Choose a void reason")
		case errors.Is(err, services.ErrReasonsUnverified):
			fail(c, http.StatusBadGateway, err, "Could not validate the void reason")
		case errors.Is(err, services.ErrSampleNotFound):
			abort(c, http.StatusNotFound, "Sample not found")
		case errors.Is(err, services.ErrSampleIntegrity):
			abort(c, http.StatusConflict, sampleIntegrityMessage)
		case errors.Is(err, services.ErrSampleNotTesting):
			abort(c, http.StatusConflict, "Only a sample in TESTING can be voided")
		case errors.Is(err, services.ErrNotIndependent):
			abort(c, http.StatusConflict, "You submitted a result for this sample, so another Quality Manager must void it")
		case errors.Is(err, services.ErrUnattributedResult):
			abort(c, http.StatusConflict, "The sample has a result with no recorded submitter and cannot be voided")
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Could not void sample")
		default:
			c.JSON(http.StatusOK, sample)
		}
	}
}
