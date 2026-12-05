package response

var (
	ResponseInternalServerError = ResponseErrorOf("Internal server error")
	ResponseMethodNotAllowed    = ResponseErrorOf("Method not allowed")
	ResponseNotFound            = ResponseErrorOf("Not found")
	ResponseForbidden           = ResponseErrorOf("Forbidden")
)

func ResponseErrorOf(message string) ResponseT[any] {
	return ResponseT[any]{
		Message: message,
	}
}
