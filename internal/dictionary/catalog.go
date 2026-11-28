package dictionary

const customDefaultPriority = 100

// ProviderCatalog lists every code-supported dictionary provider in default order.
// Adding a new provider means adding an adapter here, not accepting arbitrary JSON.
func ProviderCatalog() []ProviderCatalogEntry {
	catalog := make([]ProviderCatalogEntry, 0, len(Presets)+1)
	for _, preset := range Presets {
		catalog = append(catalog, ProviderCatalogEntry{
			Kind: preset.Kind, Name: preset.Name, DefaultPriority: preset.DefaultPriority,
			Preset: true, SignupURL: preset.SignupURL, RequiresAPIKey: true,
			Directions: cloneDirections(preset.Directions),
		})
	}
	catalog = append(catalog, ProviderCatalogEntry{
		Kind: KindCustom, Name: "PandaLibrary-Compatible API", DefaultPriority: customDefaultPriority,
		Advanced: true, SupportsBaseURL: true, Directions: []Direction{},
	})
	return catalog
}

// CatalogByKind returns the code-owned definition for kind.
func CatalogByKind(kind string) (ProviderCatalogEntry, bool) {
	for _, entry := range ProviderCatalog() {
		if entry.Kind == kind {
			return entry, true
		}
	}
	return ProviderCatalogEntry{}, false
}
