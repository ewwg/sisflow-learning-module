package governance

import "testing"

func TestValidateAssignmentExecutionSpec(t *testing.T) {
	tests := []struct {
		name      string
		spec      *ExecutionSpec
		wantError string
	}{
		{
			name: "background task without course",
			spec: &ExecutionSpec{Mode: "background"},
		},
		{
			name:      "background task rejects course binding",
			spec:      &ExecutionSpec{Mode: "background", CourseID: "course-1"},
			wantError: "background execution must not specify course fields",
		},
		{
			name: "user dialogue without course",
			spec: &ExecutionSpec{Mode: "user_dialogue"},
		},
		{
			name:      "user dialogue rejects course binding",
			spec:      &ExecutionSpec{Mode: "user_dialogue", AssignmentItemID: "item-1"},
			wantError: "user_dialogue execution must not specify course fields",
		},
		{
			name:      "learning requires all course fields",
			spec:      &ExecutionSpec{Mode: "learning", CourseID: "course-1", CourseVersion: "v1"},
			wantError: "execution.assignment_item_id, course_id and course_version are required",
		},
		{
			name: "learning with complete course binding",
			spec: &ExecutionSpec{Mode: "learning", AssignmentItemID: "item-1", CourseID: "course-1", CourseVersion: "v1"},
		},
		{
			name: "legacy empty mode remains learning",
			spec: &ExecutionSpec{AssignmentItemID: "item-1", CourseID: "course-1", CourseVersion: "v1"},
		},
		{
			name:      "unknown mode rejected",
			spec:      &ExecutionSpec{Mode: "interactive"},
			wantError: `unsupported assignment execution mode "interactive"`,
		},
		{
			name: "nil execution remains optional",
			spec: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateAssignmentExecutionSpec(tt.spec)
			if tt.wantError == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantError {
				t.Fatalf("error = %v, want %q", err, tt.wantError)
			}
		})
	}
}
