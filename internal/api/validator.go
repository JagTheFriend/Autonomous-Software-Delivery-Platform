package api

import (
	"errors"
	"fmt"

	"github.com/go-playground/validator/v10"
)

type apiValidator struct {
	v *validator.Validate
}

func NewValidator() *apiValidator {
	return &apiValidator{v: validator.New()}
}

func (cv *apiValidator) Validate(i any) error {
	if err := cv.v.Struct(i); err != nil {
		var verrs validator.ValidationErrors
		if errors.As(err, &verrs) {
			return newError(422, "validation_failed", formatValidationError(verrs))
		}
		return newError(422, "validation_failed", "invalid request")
	}
	return nil
}

func formatValidationError(errs validator.ValidationErrors) string {
	if len(errs) == 0 {
		return "invalid request"
	}
	first := errs[0]
	return fmt.Sprintf("field %s failed %s validation", first.Field(), first.Tag())
}
