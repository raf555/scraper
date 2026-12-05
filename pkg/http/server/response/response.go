package response

type (
	ResponseT[T any] struct {
		Message   string      `json:"message"`
		Data      T           `json:"data,omitempty"`
		ErrorData []ErrorData `json:"error_data,omitempty"`
	}

	ErrorData struct {
		Key   string `json:"key"`
		Value string `json:"value"`
		Data  any    `json:"data,omitempty"`
	}
)

func Response(message string) ResponseT[any] {
	return ResponseT[any]{
		Message: message,
	}
}

func ResponseOf[T any](message string, data T) *ResponseT[T] {
	return &ResponseT[T]{
		Message: message,
		Data:    data,
	}
}
