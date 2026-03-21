package domain

import "testing"

func TestNewAppName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{
			name:    "valid name",
			input:   "valid-app",
			wantErr: false,
		},
		{
			name:    "empty name",
			input:   "",
			wantErr: true,
		},
		{
			name:    "name with dot",
			input:   "invalid.app",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewAppName(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("NewAppName() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && string(got) != tt.input {
				t.Errorf("NewAppName() = %v, want %v", got, tt.input)
			}
		})
	}
}

func TestNewTargetName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{
			name:    "valid name",
			input:   "valid-target",
			wantErr: false,
		},
		{
			name:    "empty name",
			input:   "",
			wantErr: true,
		},
		{
			name:    "name with dot",
			input:   "invalid.target",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewTargetName(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("NewTargetName() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && string(got) != tt.input {
				t.Errorf("NewTargetName() = %v, want %v", got, tt.input)
			}
		})
	}
}
