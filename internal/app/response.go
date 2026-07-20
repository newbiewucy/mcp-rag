package app

type ToolResponse[T any] struct {
	Status  string `json:"status" jsonschema:"execution status"`
	Message string `json:"message" jsonschema:"human-readable result summary"`
	Data    T      `json:"data,omitempty" jsonschema:"structured result payload"`
}

func Planned[T any](message string, data T) ToolResponse[T] {
	return ToolResponse[T]{
		Status:  "planned",
		Message: message,
		Data:    data,
	}
}

func OK[T any](message string, data T) ToolResponse[T] {
	return ToolResponse[T]{
		Status:  "ok",
		Message: message,
		Data:    data,
	}
}
