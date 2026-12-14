package content


type Lesson struct {

	ID int64 `json:"id"`

	Code string `json:"code"`

	Title string `json:"title"`

	Body map[string]any `json:"body"`

}