package store

import (
	"slices"
	"testing"
)

func TestChristmasFilmsUseTitleWordsAndExactKeywords(t *testing.T) {
	ctx := t.Context()
	st := openTest(t)
	lib, err := st.SyncLibrary(ctx, "Films", "movies", "", []string{"/films"})
	if err != nil {
		t.Fatal(err)
	}
	for _, film := range []struct{ title, overview, keyword string }{
		{"Home Alone", "A boy is left behind.", "Christmas"},
		{"Christmas: The Special", "", ""},
		{"The Grinch", "", ""},
		{"The Santa Clause 2", "", ""},
		{"A Very Merry X-Mas!", "", ""},
		{"Scary Movie", "They have to defend themselves.", "parody"},
		{"Predator", "Soldiers find themselves hunted.", "alien"},
		{"Heat", "A Christmas-time heist.", "los angeles"},
		{"Santa Monica", "", "santa monica"},
		{"Undercover Holiday", "", "post-christmas sale"},
		{"Unchristmassy", "", ""},
	} {
		item := &Item{LibraryID: lib, Kind: "movie", Title: film.title, Overview: film.overview, MetadataState: "matched"}
		id, _, err := st.EnsureItem(ctx, item, film.title)
		if err != nil {
			t.Fatal(err)
		}
		item.ID = id
		if err := st.UpdateMetadata(ctx, item); err != nil {
			t.Fatal(err)
		}
		file, err := st.SaveFile(ctx, &MediaFile{LibraryID: lib, Path: "/films/" + film.title + ".mkv", Size: 1, ModTime: 1}, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetFileItems(ctx, file, []string{id}, 0); err != nil {
			t.Fatal(err)
		}
		if film.keyword != "" {
			if err := st.SetAltTitlesKeywords(ctx, id, nil, []string{film.keyword}); err != nil {
				t.Fatal(err)
			}
		}
	}
	items, total, err := st.ListItems(ctx, ItemQuery{LibraryID: lib, Christmas: true, Sort: "title"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range items {
		got = append(got, item.Title)
	}
	slices.Sort(got)
	want := []string{"A Very Merry X-Mas!", "Christmas: The Special", "Home Alone", "The Grinch", "The Santa Clause 2"}
	if total != len(want) || !slices.Equal(got, want) {
		t.Fatalf("seasonal titles %v (total %d), want %v", got, total, want)
	}
	_, aboutTotal, err := st.ListItems(ctx, ItemQuery{LibraryID: lib, About: []string{"elves"}})
	if err != nil || aboutTotal != 2 {
		t.Fatalf("general About filtering changed: %d results, err=%v", aboutTotal, err)
	}
}
