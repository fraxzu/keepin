package youtube

import (
	"encoding/json"
	"strconv"
	"strings"
)

// playerAnswer is what Keepin reads of the player API's answer.
type playerAnswer struct {
	ResponseContext struct {
		VisitorData string `json:"visitorData"`
	} `json:"responseContext"`
	PlayabilityStatus struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"playabilityStatus"`
	VideoDetails struct {
		VideoID       string `json:"videoId"`
		Title         string `json:"title"`
		Author        string `json:"author"`
		LengthSeconds number `json:"lengthSeconds"`
		IsLive        bool   `json:"isLive"`
		IsLiveContent bool   `json:"isLiveContent"`
		Thumbnail     struct {
			Thumbnails []struct {
				URL    string `json:"url"`
				Width  number `json:"width"`
				Height number `json:"height"`
			} `json:"thumbnails"`
		} `json:"thumbnail"`
	} `json:"videoDetails"`
	PlayerConfig struct {
		AudioConfig struct {
			LoudnessDB *number `json:"loudnessDb"`
		} `json:"audioConfig"`
	} `json:"playerConfig"`
	StreamingData struct {
		ExpiresInSeconds number         `json:"expiresInSeconds"`
		Formats          []playerFormat `json:"formats"`
		AdaptiveFormats  []playerFormat `json:"adaptiveFormats"`
		Playlist         string         `json:"hlsManifestUrl"`
	} `json:"streamingData"`
}

// playerFormat is one stream as the player API lists it.
type playerFormat struct {
	Itag              number            `json:"itag"`
	URL               string            `json:"url"`
	SignatureCipher   string            `json:"signatureCipher"`
	MimeType          string            `json:"mimeType"`
	Width             number            `json:"width"`
	Height            number            `json:"height"`
	FPS               number            `json:"fps"`
	Bitrate           number            `json:"bitrate"`
	AverageBitrate    number            `json:"averageBitrate"`
	ContentLength     number            `json:"contentLength"`
	ApproxDurationMs  number            `json:"approxDurationMs"`
	AudioChannels     number            `json:"audioChannels"`
	AudioSampleRate   number            `json:"audioSampleRate"`
	SpatialAudioType  string            `json:"spatialAudioType"`
	IsDrc             bool              `json:"isDrc"`
	LoudnessDB        *number           `json:"loudnessDb"`
	Type              string            `json:"type"`
	TargetDurationSec number            `json:"targetDurationSec"`
	LastModified      string            `json:"lastModified"`
	DrmFamilies       []json.RawMessage `json:"drmFamilies"`
	IndexRange        *struct {
		Start number `json:"start"`
		End   number `json:"end"`
	} `json:"indexRange"`
	AudioTrack *struct {
		ID             string `json:"id"`
		DisplayName    string `json:"displayName"`
		AudioIsDefault bool   `json:"audioIsDefault"`
	} `json:"audioTrack"`
}

// number is a number the API sends as a JSON number or as a string of one.
type number float64

func (n *number) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*n = number(v)
	return nil
}
