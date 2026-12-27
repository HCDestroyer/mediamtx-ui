package playout

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The categories of the library. A file has the category of the folder it is in; one put in a category by hand has
// that one instead. That is only a note kept in library.json: no file is moved, renamed or deleted for it.

const (
	categoryMax   = 60  // letters of a name
	categoriesMax = 200 // made by hand
)

// Errors of the categories.
var (
	ErrCategoryName  = errors.New("a category needs a name of up to 60 letters")
	ErrCategoryTaken = errors.New("that category exists")
	ErrNoCategory    = errors.New("no such category")
	ErrCategories    = errors.New("too many categories")
)

// Category is a category of the library and how many tracks it holds.
type Category struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	// Folder is how many of them are there for the folder they are in.
	Folder int `json:"folder,omitempty"`
	// Made says it was made by hand: it stays while empty, and it can be removed.
	Made bool `json:"made,omitempty"`
}

// categoryLocked is the category of a track: the one it was put in, or its folder's.
func (l *Library) categoryLocked(t Track) string {
	if t.Own != "" {
		return t.Own
	}
	return categoryOf(t.Path, l.folders)
}

// categoriesLocked are all of them by name. Names that differ only in capitals are one.
func (l *Library) categoriesLocked() []Category {
	at := map[string]int{}
	out := []Category{}
	entry := func(name string) *Category {
		key := strings.ToLower(name)
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			out = append(out, Category{Name: name})
		}
		return &out[i]
	}
	for _, name := range l.made {
		entry(name).Made = true
	}
	for _, t := range l.tracks {
		if name := l.categoryLocked(t); name != "" {
			c := entry(name)
			c.Count++
			if t.Own == "" {
				c.Folder++
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (l *Library) findCategoryLocked(name string) (Category, bool) {
	all := l.categoriesLocked()
	i := slices.IndexFunc(all, func(c Category) bool { return strings.EqualFold(c.Name, strings.TrimSpace(name)) })
	if i < 0 {
		return Category{}, false
	}
	return all[i], true
}

// AddCategory makes an empty category.
func (l *Library) AddCategory(name string) error {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > categoryMax || strings.ContainsFunc(name, unicode.IsControl) {
		return ErrCategoryName
	}
	l.mu.Lock()
	_, taken := l.findCategoryLocked(name)
	switch {
	case taken:
		l.mu.Unlock()
		return ErrCategoryTaken
	case len(l.made) >= categoriesMax:
		l.mu.Unlock()
		return ErrCategories
	}
	l.made = append(l.made, name)
	l.mu.Unlock()
	return l.save()
}

// RemoveCategory forgets a category made by hand: its tracks go back to their folder's.
func (l *Library) RemoveCategory(name string) error {
	l.mu.Lock()
	i := slices.IndexFunc(l.made, func(n string) bool { return strings.EqualFold(n, name) })
	if i < 0 {
		l.mu.Unlock()
		return ErrNoCategory
	}
	l.made = slices.Delete(slices.Clone(l.made), i, i+1)
	for p, t := range l.tracks {
		if strings.EqualFold(t.Own, name) {
			t.Own = ""
			l.tracks[p] = t
		}
	}
	l.mu.Unlock()
	return l.save()
}

// PutInCategory puts the tracks of add in a category, taking them out of the one they were in, and gives those of
// remove back to their folder's. Paths the library does not know are left out.
func (l *Library) PutInCategory(name string, add, remove []string) error {
	l.mu.Lock()
	c, ok := l.findCategoryLocked(name)
	if !ok {
		l.mu.Unlock()
		return ErrNoCategory
	}
	for _, p := range remove {
		if t, ok := l.tracks[p]; ok && strings.EqualFold(t.Own, c.Name) {
			t.Own = ""
			l.tracks[p] = t
		}
	}
	for _, p := range add {
		if t, ok := l.tracks[p]; ok {
			t.Own = c.Name
			if strings.EqualFold(categoryOf(p, l.folders), c.Name) {
				t.Own = "" // it is there already, for its folder
			}
			l.tracks[p] = t
		}
	}
	l.mu.Unlock()
	return l.save()
}
