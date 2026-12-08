package cli

import (
	"errors"
	"testing"

	"github.com/Austinjayaraj/s247Cli/internal/api"
	"github.com/Austinjayaraj/s247Cli/internal/output"
)

func TestAPIErrorPlanWithoutAPI(t *testing.T) {
	// Message seen live from an IN-DC account whose plan lacks API access.
	err := apiError(&api.Error{HTTPStatus: 401, Message: "API is not supported for this pack. Please upgrade to plans that support API"})
	var oe *output.Error
	if !errors.As(err, &oe) {
		t.Fatalf("want *output.Error, got %T", err)
	}
	if oe.Code != "plan_no_api" || oe.Exit != output.ExitAuth {
		t.Fatalf("got code=%q exit=%d", oe.Code, oe.Exit)
	}
}
