package extract

// ExtractorVersion is bumped when extraction output changes: stored pages of an older
// version are re-fetched unconditionally, because a 304 would keep markdown the new rules
// never produced. Mirrors EXTRACTOR_VERSION in python/staxdocs/store.py.
const ExtractorVersion = 3
