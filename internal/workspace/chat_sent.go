package workspace

import (
	"encoding/base64"
	"strings"
)

// Each message ais sends to an agent keeps a record of what went with it, so
// the app can show exactly what was sent: the agent, the folder, the model
// and permission settings, the message and its images. A review's diff is
// not stored twice; the record says it followed.

// SentTurn is what ais sent to the agent with one message.
type SentTurn struct {
	Tool string `json:"tool"`
	// Folder is where the agent worked; empty for a review, which runs in an
	// empty temporary folder.
	Folder  string `json:"folder,omitempty"`
	Review  bool   `json:"review,omitempty"`
	Resumed bool   `json:"resumed,omitempty"`
	// Configured is set when ais chose the model; otherwise the agent used
	// its own setting. An empty Model is the agent's default model.
	Configured bool   `json:"configured,omitempty"`
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	// Permissions says what the agent may do, in words.
	Permissions string `json:"permissions"`
	WebSearch   string `json:"webSearch,omitempty"`
	// Bytes is the size of the message text sent.
	Bytes int `json:"bytes"`
	// Text is the message as sent, when the conversation shows something
	// else. For a review it stops before the diff, and WithDiff is set.
	Text     string      `json:"text,omitempty"`
	WithDiff bool        `json:"withDiff,omitempty"`
	Images   []SentImage `json:"images,omitempty"`
}

// SentImage is an image attached to a message.
type SentImage struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Bytes     int    `json:"bytes"`
}

const diffMarker = "\n\nDIFF:\n"

// sentTurn records a turn about to start. display is what the conversation
// shows of the message.
func sentTurn(state ChatState, text, display string, images []savedImage) *SentTurn {
	sent := &SentTurn{Tool: state.Tool, Folder: state.Project, Resumed: state.SessionID != "", Bytes: len(text)}
	if state.Settings.Configured {
		sent.Configured = true
		sent.Model = state.Settings.Model
		sent.Effort = state.Settings.Effort
	}
	if state.Review != nil {
		sent.Review = true
		sent.Folder = ""
		sent.Permissions = "Review only: it works in an empty folder and can't change files or use tools that need approval."
	} else {
		for _, option := range chatModes(state.Tool) {
			if option.ID == state.Mode {
				sent.Permissions = option.Label + ": " + option.Detail
			}
		}
		if state.Tool == "codex" {
			sent.WebSearch = state.WebSearch
		}
	}
	if text != display {
		sent.Text = text
		if state.Review != nil {
			if cut := strings.Index(text, diffMarker); cut >= 0 {
				sent.Text = text[:cut]
				sent.WithDiff = true
			}
		}
	}
	for _, image := range images {
		// The data was checked when the image was saved; padding aside, four
		// characters hold three bytes.
		size := base64.StdEncoding.DecodedLen(len(image.Data)) - strings.Count(image.Data[max(0, len(image.Data)-2):], "=")
		sent.Images = append(sent.Images, SentImage{Name: image.Name, MediaType: image.MediaType, Bytes: size})
	}
	return sent
}
