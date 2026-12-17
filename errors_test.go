package common

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestEchoErrorHandler(t *testing.T) {
	var (
		e        = echo.New()
		notFound = Errorf(ErrObjectNotFound, "xyz")
	)

	var variants = []struct {
		err  error
		code int
	}{
		{ErrObjectNotFound, http.StatusInternalServerError},                // raw return is an implementation error
		{notFound, http.StatusNotFound},                                    // wrapped with msg is good and returns 404
		{Errorf(notFound).Str("key", "val"), http.StatusNotFound},          // try with attribute
		{Errorf(notFound, "wrapped w/o code"), http.StatusNotFound},        // wrapping an err should "bubble" its code
		{Errorf(notFound, "wrapped w/code", http.StatusOK), http.StatusOK}, // unless code is specified
		{Errorf(Errorf(Errorf(notFound), http.StatusOK)), http.StatusOK},   // should work even in more complex error trees
	}

	for _, tc := range variants {
		req := httptest.NewRequest("GET", "/", nil)
		rec := httptest.NewRecorder()

		c := e.NewContext(req, rec)

		HTTPErrorHandler(e)(tc.err, c)

		if rec.Code != tc.code {
			t.Errorf("expected http code %v but got %v", tc.code, rec.Code)
		}
		if !errors.Is(tc.err, ErrObjectNotFound) { // check that variants satisfy this common pattern
			t.Errorf("err did not match source ErrObjectNotFound: %v", tc.err)
		}
	}
}

func TestIsHttpError(t *testing.T) {
	notFound := Errorf(ErrObjectNotFound, "xyz")

	var variants = []struct {
		err  error
		code int
		want bool
	}{
		{nil, http.StatusNotFound, false},
		{ErrObjectNotFound, http.StatusNotFound, false},
		{notFound, http.StatusNotFound, true},
		{notFound, http.StatusInternalServerError, false},
		{fmt.Errorf("wrapped: %w", notFound), http.StatusNotFound, true},
		{Errorf(notFound, http.StatusOK), http.StatusNotFound, false}, // outermost code wins, as in the handler
		{echo.NewHTTPError(http.StatusConflict), http.StatusConflict, true},
	}

	for _, tc := range variants {
		if got := IsHttpError(tc.err, tc.code); got != tc.want {
			t.Errorf("IsHttpError(%v, %d) = %v, want %v", tc.err, tc.code, got, tc.want)
		}
	}
}

func TestErrorText(t *testing.T) {
	cause := errors.New("context canceled")

	var variants = []struct {
		err  error
		want string
	}{
		{Errorf(Errorf(cause)), "(500) [location]: (500) [location]: context canceled"},
		{Errorf(cause, http.StatusBadGateway), "(502) [location]: context canceled"},
		{Errorf(Errorf(cause), "could not get course"), "could not get course (500) [location]: (500) [location]: context canceled"},
		{Errorf(nil), "unknown error (500) [location]"}, // no cause to show
	}

	var location = regexp.MustCompile(`[\w_\.]+\:\d+`)

	for _, tc := range variants {
		if got := location.ReplaceAllString(tc.err.Error(), "location"); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}

	// clients must still get the generic message, not the cause
	if msg := Errorf(cause).Message; msg != "unknown error" {
		t.Errorf("response message = %q", msg)
	}
}

func TestErrorTrace(t *testing.T) {
	var variants = []struct {
		err   error
		trace string
	}{
		{ErrObjectNotFound, `> error: object not found`},
		{Errorf(Errorf(ErrObjectNotFound, "xyz"), "abc").Str("key", "val"), strings.TrimSpace(`
			> location (404): "abc"
			| [map] key:val
			\ location (404): "xyz"
			  \ error: object not found`),
		},
	}

	var location = regexp.MustCompile(`[\w_\.]+\:\d+`)

	for _, tc := range variants {
		trace := FullErrorTrace(tc.err)

		actual := bufio.NewScanner(strings.NewReader(trace))
		expect := bufio.NewScanner(strings.NewReader(tc.trace))
		for actual.Scan() && expect.Scan() {
			var (
				actual = strings.TrimSpace(actual.Text())
				expect = strings.TrimSpace(expect.Text())
			)

			actual = location.ReplaceAllString(actual, "location")

			if actual != expect {
				t.Errorf("line %q != %q", expect, actual)
			}
		}
	}
}
