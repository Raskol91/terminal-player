package tui

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi/sixel"
	"golang.org/x/image/draw"
)

//go:embed assets/spotify-white.png
var lightLogo []byte

//go:embed assets/spotify-black.png
var darkLogo []byte

var whiteWordmark, _ = png.Decode(bytes.NewReader(lightLogo))
var blackWordmark, _ = png.Decode(bytes.NewReader(darkLogo))

var coverHTTP = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !isSpotifyImage(req.URL) {
			return errors.New("invalid Spotify artwork redirect")
		}
		return nil
	},
}

func isSpotifyImage(target *url.URL) bool {
	if target.Scheme != "https" || target.User != nil || (target.Port() != "" && target.Port() != "443") {
		return false
	}
	host := strings.ToLower(target.Hostname())
	return strings.HasSuffix(host, ".scdn.co") || strings.HasSuffix(host, ".spotifycdn.com")
}

func fetchCover(ctx context.Context, link string) (image.Image, error) {
	target, err := url.Parse(link)
	if err != nil || !isSpotifyImage(target) {
		return nil, errors.New("invalid Spotify artwork URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := coverHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("Spotify artwork unavailable")
	}
	const maxSize = 5 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxSize+1))
	if err != nil || len(data) > maxSize {
		return nil, errors.New("Spotify artwork could not be read")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 2048 || config.Height > 2048 {
		return nil, errors.New("Spotify artwork is not a supported image")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	return source, err
}

func encodeSixel(img image.Image, width, height int) string {
	bounds := img.Bounds()
	scale := min(float64(width)/float64(bounds.Dx()), float64(height)/float64(bounds.Dy()))
	pixels := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))))
	draw.ApproxBiLinear.Scale(pixels, pixels.Bounds(), img, bounds, draw.Src, nil)
	var body strings.Builder
	if err := (&sixel.Encoder{}).Encode(&body, pixels); err != nil {
		return ""
	}
	return "\x1bP0;1q" + body.String() + "\x1b\\"
}
