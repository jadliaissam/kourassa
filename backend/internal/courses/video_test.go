package courses

import "testing"

func TestEmbedURL(t *testing.T) {
	all := AllProviders
	for in, want := range map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s":                     "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=abc":                                   "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":                             "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                            "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ":                    "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		" HTTPS://WWW.YOUTUBE.COM/watch?v=dQw4w9WgXcQ ":                         "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		"https://vimeo.com/76979871":                                            "https://player.vimeo.com/video/76979871",
		"https://vimeo.com/76979871/8272a5d2a1":                                 "https://player.vimeo.com/video/76979871?h=8272a5d2a1",
		"https://player.vimeo.com/video/76979871?h=8272a5d2a1&app=1":            "https://player.vimeo.com/video/76979871?h=8272a5d2a1",
		"https://drive.google.com/file/d/1A2b3C4d5E6f7G8h9I0j/view?usp=sharing": "https://drive.google.com/file/d/1A2b3C4d5E6f7G8h9I0j/preview",
		"https://drive.google.com/open?id=1A2b3C4d5E6f7G8h9I0j":                 "https://drive.google.com/file/d/1A2b3C4d5E6f7G8h9I0j/preview",
	} {
		if got, ok := EmbedURL(in, all); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{
		"https://evil.test/embed/dQw4w9WgXcQ",
		"https://youtube.com.evil.test/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=short",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ\"><script>",
		"javascript:alert(1)//youtube.com/watch?v=dQw4w9WgXcQ",
		"https://user:pw@www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://vimeo.com/channels/staffpicks",
		"https://vimeo.com/76979871/NOT-A-HASH",
		"https://drive.google.com/drive/folders/1A2b3C4d5E6f7G8h9I0j",
		"https://docs.google.com/file/d/1A2b3C4d5E6f7G8h9I0j/view",
		"ftp://youtube.com/watch?v=dQw4w9WgXcQ",
	} {
		if got, ok := EmbedURL(in, all); ok {
			t.Errorf("%s accepted as %q", in, got)
		}
	}
	// A provider that is off.
	if _, ok := EmbedURL("https://vimeo.com/76979871", []string{ProviderYouTube}); ok {
		t.Error("vimeo accepted while off")
	}
}
