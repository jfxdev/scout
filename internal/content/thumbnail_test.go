package content

import "testing"

func TestThumbnail(t *testing.T) {
	const base = "https://news.example.test/posts/42/"
	for _, tc := range []struct {
		name string
		html string
		want string
	}{
		{
			name: "left-aligned cover after other images",
			html: `<p><img class="wp-smiley" src="/reaction.png"><img width="16" src="/dot.png"></p>
				<div class="swiper"><img src="/slide.jpg"></div>
				<p><a href="../art.jpg"><img class="wp-image-42 alignleft" src="../art.jpg"></a></p>
				<p><img src="/pixel.gif"><img src="/screenshot.jpg"></p>`,
			want: "https://news.example.test/posts/art.jpg",
		},
		{
			name: "labeled cover with lazy source",
			html: `<img class="alignleft" src="/photo.jpg">
				<img alt="Capa da edição" data-original="data:image/gif;base64,AA==" data-src="/art.jpg" src="/blank.gif">`,
			want: "https://news.example.test/art.jpg",
		},
		{
			name: "first valid image without a cover label",
			html: `<img src="/pixel.gif"><img data-sanitized-class="feed-icon" src="/bookmark.png"><img hidden src="/hidden.png">
				<img class="cover" src="http://127.0.0.1/a.jpg"><img src="/photo.jpg"><img src="/later.jpg">`,
			want: "https://news.example.test/photo.jpg",
		},
		{
			name: "no usable image",
			html: `<template><img src="/template.jpg"></template><img src="javascript:alert(1)">
				<img src="https://[broken"><img height="1" src="/track.gif"><img class="emoji" src="/smile.png">`,
		},
		{
			name: "no image",
			html: `<p>Somente texto.</p>`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Thumbnail(tc.html, base); got != tc.want {
				t.Errorf("Thumbnail() = %q, want %q", got, tc.want)
			}
		})
	}
}
