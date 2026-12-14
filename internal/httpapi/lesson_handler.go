package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)



type LessonHandler struct {

	contentDir string

}



func NewLessonHandler(contentDir string) *LessonHandler {

	return &LessonHandler{

		contentDir: contentDir,

	}

}



func (h *LessonHandler) GetLesson(

	w http.ResponseWriter,

	r *http.Request,

) {


	id := strings.TrimPrefix(

		r.URL.Path,

		"/api/lessons/",

	)



	if id == "" {

		http.Error(

			w,

			"lesson id required",

			http.StatusBadRequest,

		)

		return

	}



	path := filepath.Join(

		h.contentDir,

		"lessons",

		id+".json",

	)



	data, err := os.ReadFile(path)


	if err != nil {

		http.Error(

			w,

			"lesson not found",

			http.StatusNotFound,

		)

		return

	}



	w.Header().Set(

		"Content-Type",

		"application/json",

	)



	var result any


	if err := json.Unmarshal(data, &result); err != nil {


		http.Error(

			w,

			"invalid json",

			http.StatusInternalServerError,

		)

		return

	}



	json.NewEncoder(w).Encode(result)

}