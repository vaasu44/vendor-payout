package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"vendorpayout/internal/domain"
	"vendorpayout/internal/service"

	"github.com/labstack/echo/v4"
)

type Handler struct{ svc *service.Service }

func New(s *service.Service) *Handler { return &Handler{svc: s} }

func (h *Handler) Register(e *echo.Echo) {
	e.POST("/shipments/upload", h.upload)
	e.POST("/payouts/calculate", h.calculate)
	e.GET("/payouts", h.list)
	e.POST("/payouts/:id/approve", h.approve)
	e.POST("/payouts/:id/send", h.send)
}

func fail(c echo.Context, err error) error {
	code, msg := http.StatusInternalServerError, "internal server error"
	switch {
	case errors.Is(err, domain.ErrBadInput):
		code, msg = http.StatusBadRequest, err.Error()
	case errors.Is(err, domain.ErrNotFound):
		code, msg = http.StatusNotFound, "payout not found"
	case errors.Is(err, domain.ErrInvalidTransition):
		code, msg = http.StatusConflict, err.Error()
	default:
		c.Logger().Error(err)
	}
	return c.JSON(code, map[string]string{"error": msg})
}

func (h *Handler) upload(c echo.Context) error {
	fh, err := c.FormFile("file")
	if err != nil {
		return fail(c, fmt.Errorf("%w: multipart field 'file' is required", domain.ErrBadInput))
	}
	f, err := fh.Open()
	if err != nil {
		return fail(c, err)
	}
	defer f.Close()
	res, err := h.svc.Upload(c.Request().Context(), f)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, res)
}

func (h *Handler) calculate(c echo.Context) error {
	out, err := h.svc.Calculate(c.Request().Context(), c.QueryParam("week"))
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *Handler) list(c echo.Context) error {
	limit, offset := 50, 0
	if v := c.QueryParam("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return fail(c, fmt.Errorf("%w: limit must be 1-200", domain.ErrBadInput))
		}
		limit = n
	}
	if v := c.QueryParam("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fail(c, fmt.Errorf("%w: offset must be >= 0", domain.ErrBadInput))
		}
		offset = n
	}
	out, err := h.svc.List(c.Request().Context(), c.QueryParam("week"), limit, offset)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *Handler) approve(c echo.Context) error {
	p, err := h.svc.Approve(c.Request().Context(), c.Param("id"))
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, p)
}

func (h *Handler) send(c echo.Context) error {
	p, err := h.svc.Send(c.Request().Context(), c.Param("id"))
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, p)
}
