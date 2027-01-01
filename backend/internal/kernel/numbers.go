package kernel

import "math"

const MaxDisplayOrder = 100_000

func ToInt32(value int) int32 {
	if value > math.MaxInt32 {
		return math.MaxInt32
	}
	if value < math.MinInt32 {
		return math.MinInt32
	}
	return int32(value)
}

func ValidateDisplayOrder(field string, value int) *ValidationError {
	if value < 0 || value > MaxDisplayOrder {
		return &ValidationError{
			Field:   field,
			Code:    "out_of_range",
			Message: "the display order must be between 0 and 100000",
		}
	}
	return nil
}
