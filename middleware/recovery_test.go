package middleware

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/internal/testutil"
)

func newBufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

func TestRecoveryReturns500WithoutLeakingDetails(t *testing.T) {
	logger, buf := newBufferLogger()
	r := minimux.New()
	r.Use(RecoveryWithLogger(logger))
	r.GET("/boom", func(c *minimux.Context) { panic("secret-db-password") })

	rec := testutil.Serve(t, r, "GET", "/boom")
	testutil.AssertResponse(t, rec, http.StatusInternalServerError, "Internal Server Error\n")
	if strings.Contains(rec.Body.String(), "secret") {
		t.Error("panic value leaked to client")
	}
	if !strings.Contains(buf.String(), "secret-db-password") || !strings.Contains(buf.String(), "/boom") {
		t.Errorf("panic not logged: %s", buf.String())
	}
}

func TestRecoveryAfterResponseStartedAbortsConnection(t *testing.T) {
	logger, _ := newBufferLogger()
	r := minimux.New()
	r.Use(RecoveryWithLogger(logger))
	r.GET("/partial", func(c *minimux.Context) {
		_ = c.String(http.StatusOK, "partial")
		panic(fmt.Errorf("late failure"))
	})

	testutil.ExpectPanic(t, http.ErrAbortHandler.Error(), func() { testutil.Serve(t, r, "GET", "/partial") })
}

func TestRecoveryPropagatesErrAbortHandler(t *testing.T) {
	logger, buf := newBufferLogger()
	r := minimux.New()
	r.Use(RecoveryWithLogger(logger))
	r.GET("/abort", func(c *minimux.Context) { panic(http.ErrAbortHandler) })

	testutil.ExpectPanic(t, http.ErrAbortHandler.Error(), func() { testutil.Serve(t, r, "GET", "/abort") })
	if buf.Len() != 0 {
		t.Error("ErrAbortHandler should not be logged")
	}
}

func TestRecoveryStopsChainAndUsesDefaultLogger(t *testing.T) {
	logger, buf := newBufferLogger()
	prev := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(prev)

	r := minimux.New()
	var postNext bool
	r.Use(func(c *minimux.Context) { c.Next(); postNext = true })
	r.Use(Recovery())
	r.GET("/boom", func(c *minimux.Context) { panic("x") }, func(c *minimux.Context) { t.Error("ran after panic") })

	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/boom"), http.StatusInternalServerError, "")
	if !postNext {
		t.Error("outer middleware should resume after recovery")
	}
	if !strings.Contains(buf.String(), "panic recovered") {
		t.Error("default logger not used")
	}
}

func TestRecoveryNoPanic(t *testing.T) {
	r := minimux.New()
	r.Use(Recovery())
	r.GET("/ok", func(c *minimux.Context) { _ = c.String(http.StatusOK, "ok") })
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/ok"), http.StatusOK, "ok")
}
