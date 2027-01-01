package gamedata

import (
	"encoding/xml"
	"strings"
)

// marketCategory returns the ID of the category of an item, empty for what the market
// does not sell.
func marketCategory(item xml.StartElement) string {
	if attribute(item, "showinmarketplace") == "false" || strings.HasSuffix(attribute(item, "uniquename"), "_NONTRADABLE") {
		return ""
	}
	var path []string
	for _, level := range []string{"shopcategory", "shopsubcategory1", "shopsubcategory2", "shopsubcategory3"} {
		id := attribute(item, level)
		if id == "" {
			break
		}
		path = append(path, id)
	}
	return strings.Join(path, "/")
}

// addCategory adds a category under the last one of each level above it. Its name is the
// key of the text.
func addCategory(categories *[]Category, level int, element xml.StartElement) {
	kind, parent := "SHOPCATEGORY", ""
	for range level {
		if len(*categories) == 0 {
			return
		}
		above := &(*categories)[len(*categories)-1]
		kind, parent, categories = "SHOPSUBCATEGORY", above.ID+"/", &above.Subs
	}
	if id := attribute(element, "id"); id != "" {
		*categories = append(*categories, Category{
			ID: parent + id, Name: "@MARKETPLACEGUI_ROLLOUT_" + kind + "_" + strings.ToUpper(id),
		})
	}
}

func wantCategories(texts map[string]string, categories []Category) {
	for _, c := range categories {
		wantText(texts, c.Name)
		wantCategories(texts, c.Subs)
	}
}

// menu returns the categories that have items and a name, with their English names.
func menu(categories []Category, items []Item, texts map[string]string) []Category {
	sold := make(map[string]int) // items in each category and in those below it
	for _, item := range items {
		if item.Name == "" {
			continue
		}
		for id := item.Category; id != ""; {
			sold[id]++
			cut := strings.LastIndexByte(id, '/')
			id = id[:max(cut, 0)]
		}
	}
	var keep func([]Category) []Category
	keep = func(categories []Category) []Category {
		var kept []Category
		for _, c := range categories {
			c.Name = texts[c.Name]
			if sold[c.ID] == 0 || c.Name == "" {
				continue
			}
			c.Subs = keep(c.Subs)
			// A single one with the same items is only another click.
			for len(c.Subs) == 1 && sold[c.Subs[0].ID] == sold[c.ID] {
				c.Subs = c.Subs[0].Subs
			}
			kept = append(kept, c)
		}
		return kept
	}
	return keep(categories)
}
