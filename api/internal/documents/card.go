package documents

// A document has two layers (G107, T6166c204):
//
//   - the card — id, title, type, owner, access level and every link to
//     tasks, positions, processes and other documents. It is always in the
//     knowledge graph, and for a document outside restricted sections and
//     projects everyone sees it;
//   - the content — sections, summary, the source link, attachments, the
//     readers named by hand. Only whoever the read rule (readView.canRead)
//     admits gets it, through the one content gate (ContentGate).
//
// A document in a restricted section or bound to projects keeps its card
// hidden from whoever does not read it: it is in the graph (import matching,
// stored edges, the graph editors' map), but the portal, MCP and the bot
// show it only to its readers.

// cardOpen reports whether every authenticated user sees the document's card:
// it sits outside the restricted sections and is not a project's material.
func (g gate) cardOpen() bool {
	return g.Section == "" && normAccess(g.Access) != AccessProject
}

func (m Meta) gate() gate {
	return gate{
		Section: m.Section, Access: m.Access, OwnerUnitID: m.OwnerUnitID, ProjectIDs: m.ProjectIDs,
		Readers: m.Readers, CreatedBy: m.CreatedBy,
	}
}

// CardOpen reports whether everyone sees the document's card (cardOpen).
func (m Meta) CardOpen() bool { return m.gate().cardOpen() }

// OpenToAll reports whether everyone reads the document's content too.
func (m Meta) OpenToAll() bool { return m.gate().openToAll() }

// CardOpen reports whether everyone sees the document's card (cardOpen).
func (d Document) CardOpen() bool { return d.gate().cardOpen() }

// cardSource keeps what identifies the source — the provider and the
// normalised key the matrix links are matched by — and drops the link itself,
// which is content.
func cardSource(s *Source) *Source {
	if s == nil {
		return nil
	}
	return &Source{Provider: s.Provider, NormKey: s.NormKey}
}

// Card is the metadata without the content: what someone who does not read the
// document is shown.
func (m Meta) Card() Meta {
	m.Summary = ""
	m.Source = cardSource(m.Source)
	m.Readers = nil
	m.ContentRestricted = true
	return m
}

// Card is the document without its content (sections, summary, source link,
// history, named readers): what someone who does not read it is shown.
func (d Document) Card() Document {
	d.Summary = ""
	d.Source = cardSource(d.Source)
	d.Sections = nil
	d.History = nil
	d.Readers = nil
	d.ContentRestricted = true
	return d
}
