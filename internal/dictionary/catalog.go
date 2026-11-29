package dictionary

// ProviderCatalog lists every code-supported dictionary provider in default order.
// Adding a new provider means adding an adapter here, not accepting arbitrary JSON.
func ProviderCatalog() []ProviderCatalogEntry {
	catalog := make([]ProviderCatalogEntry, 0, len(Presets))
	for _, preset := range Presets {
		catalog = append(catalog, ProviderCatalogEntry{
			Kind: preset.Kind, Name: preset.Name, DefaultPriority: preset.DefaultPriority,
			Preset: true, SignupURL: preset.SignupURL, RequiresAPIKey: true,
			Directions: cloneDirections(preset.Directions),
		})
	}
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
