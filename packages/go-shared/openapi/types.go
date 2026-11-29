package openapi

// Info is the document's info object.
type Info struct {
	Title       string
	Version     string
	Description string
}

// Param documents a query parameter.
type Param struct {
	Name        string
	Description string
	// Type is a Go value whose type gives the parameter schema, e.g. 0 or "".
	Type     any
	Required bool
}

// Response documents one status code of an operation.
type Response struct {
	Status      int
	Description string
	// Body is a Go value whose type is the JSON body; nil means no body.
	Body any
	// ContentType overrides application/json, e.g. text/event-stream.
	ContentType string
	// Headers maps response header names to their description.
	Headers map[string]string
}

// Operation documents one public endpoint.
type Operation struct {
	Method      string
	Path        string
	ID          string
	Summary     string
	Description string
	Tags        []string
	// Household marks routes that need the X-Household-ID header.
	Household bool
	// Public marks routes that need no bearer token.
	Public bool
	Query  []Param
	// Request is a Go value whose type is the request body; nil means none.
	Request any
	// RequestContentType overrides application/json, e.g. multipart/form-data.
	RequestContentType string
	Responses          []Response
	// Errors lists the error statuses the handler answers with the error body.
	// 401 is added for every operation that is not Public.
	Errors []int
	// ErrorResponse names the error response component Errors refer to;
	// empty means "Error", the body passed to New.
	ErrorResponse string
	// MoreErrors maps further error response components to their statuses,
	// for routes whose middleware answers a different body than the handler.
	MoreErrors map[string][]int
}
