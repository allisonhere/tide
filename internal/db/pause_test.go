package db

import "testing"

// A paused folder pauses every feed in it, including feeds moved in later,
// without touching each feed's own flag: resuming the folder brings back
// whatever the feeds had before.
func TestFeedAndFolderPause(t *testing.T) {
	d := openTestDB(t)
	folderID, err := d.AddFolder("News", "")
	if err != nil {
		t.Fatal(err)
	}
	loose, _ := d.AddFeed("https://example.com/loose", "Loose", "")
	inFolder, _ := d.AddFeed("https://example.com/in", "In", "")
	if err := d.SetFeedFolder(inFolder, folderID); err != nil {
		t.Fatal(err)
	}

	if err := d.SetFeedPaused(loose, true); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFolderPaused(folderID, true); err != nil {
		t.Fatal(err)
	}

	feeds, err := d.ListFeeds()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]Feed{}
	for _, f := range feeds {
		byID[f.ID] = f
	}
	if f := byID[loose]; !f.Paused || f.FolderPaused || !f.RefreshPaused() {
		t.Errorf("loose feed = paused %v, folder paused %v; want own pause only", f.Paused, f.FolderPaused)
	}
	if f := byID[inFolder]; f.Paused || !f.FolderPaused || !f.RefreshPaused() {
		t.Errorf("feed in paused folder = paused %v, folder paused %v; want folder pause only", f.Paused, f.FolderPaused)
	}

	got, err := d.GetFeed(inFolder)
	if err != nil {
		t.Fatal(err)
	}
	if !got.FolderPaused {
		t.Error("GetFeed should report the folder's pause too")
	}

	folders, err := d.ListFolders()
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 1 || !folders[0].Paused {
		t.Fatalf("folders = %+v, want News paused", folders)
	}

	if err := d.SetFolderPaused(folderID, false); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFeedPaused(loose, false); err != nil {
		t.Fatal(err)
	}
	feeds, _ = d.ListFeeds()
	for _, f := range feeds {
		if f.RefreshPaused() {
			t.Errorf("feed %q still paused after resuming", f.Title)
		}
	}
}
