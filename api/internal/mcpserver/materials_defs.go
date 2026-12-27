package mcpserver

import "context"

type listMaterialsIn struct {
	Project  string `json:"project,omitempty" jsonschema:"optional project slug or name (list_projects): only its materials; none — only materials bound to no project"`
	Category string `json:"category,omitempty" jsonschema:"optional: brief | spec | instruction | plan | notes | review | other"`
	Search   string `json:"search,omitempty" jsonschema:"optional substring of the title, case-insensitive"`
	Offset   int    `json:"offset,omitempty" jsonschema:"paging offset; each page holds up to 50 rows"`
}

type getMaterialIn struct {
	ID     string `json:"id" jsonschema:"material id (DC…) or its link"`
	Offset int    `json:"offset,omitempty" jsonschema:"content offset in characters: meta.nextOffset of the previous page"`
}

type createMaterialIn struct {
	Title     string   `json:"title" jsonschema:"the material's title"`
	Markdown  string   `json:"markdown" jsonschema:"the content as Markdown (headings, lists, tables, fenced code with a language, links, images by URL)"`
	Projects  []string `json:"projects,omitempty" jsonschema:"project slugs or names (list_projects) to bind it to; required unless the caller is a system admin"`
	Category  string   `json:"category,omitempty" jsonschema:"brief | spec | instruction | plan | notes | review | other; a review report is closed to the review section"`
	Summary   string   `json:"summary,omitempty" jsonschema:"one or two sentences: what it is and when to read it"`
	SourceURL string   `json:"sourceUrl,omitempty" jsonschema:"where the original lives (system admins only)"`
}

type updateMaterialIn struct {
	ID       string  `json:"id" jsonschema:"material id (DC…) or its link"`
	Title    *string `json:"title,omitempty" jsonschema:"new title"`
	Markdown *string `json:"markdown,omitempty" jsonschema:"new content as Markdown; replaces the whole content"`
	Summary  *string `json:"summary,omitempty" jsonschema:"new summary; empty clears it"`
	Category *string `json:"category,omitempty" jsonschema:"brief | spec | instruction | plan | notes | review | other"`
}

type linkMaterialIn struct {
	ID      string `json:"id" jsonschema:"material id (DC…) or its link"`
	Project string `json:"project" jsonschema:"project slug or name (list_projects)"`
	Unlink  bool   `json:"unlink,omitempty" jsonschema:"true takes the material off the project instead"`
}

// materialDefs are the opt-in material tools: reads with a MaterialSource
// (mcp.materials), writes on top with a MaterialWriter (mcp.materials_write).
func (t *Tools) materialDefs() []ToolDef {
	if !t.materialsOn() {
		return nil
	}
	defs := []ToolDef{
		def("list_materials", "Project materials: the portal documents the caller may read — briefs, specs, instructions, plans, notes, review reports — title-sorted, 50 per page; numbers.total is the full count. Read a project's materials before working on its tasks. Rows: key, title, category, projects, summary, updatedAt, url. An empty list means none match — say so.",
			func(ctx context.Context, in listMaterialsIn) Envelope {
				return t.ListMaterials(ctx, ListMaterialsIn(in))
			}),
		def("get_material", "One material: its card in meta (title, category, projects, summary, status, sourceUrl, updatedAt, url) and its content as Markdown in content, 12000 characters per page — when meta.nextOffset is set, call again with that offset for the rest. Same rights as reading it in OpsCore.",
			func(ctx context.Context, in getMaterialIn) Envelope { return t.GetMaterial(ctx, in.ID, in.Offset) }),
	}
	if t.materialWriter != nil && t.on().MaterialsWrite {
		defs = append(defs, t.materialWriteDefs()...)
	}
	for i := range defs {
		defs[i].notForGuide = true
	}
	return defs
}

func (t *Tools) materialWriteDefs() []ToolDef {
	const writeNote = " Acts as the caller with exactly the rights they have in the OpsCore UI; replies with the material's card (no content), parser warnings in defects. E-REJECTED / E-FORBIDDEN hints carry the server's reason — relay it, do not retry blindly."
	return []ToolDef{
		def("create_material", "Create a material from Markdown: a plan, an instruction, the result of an analysis. A system admin may create one anywhere; anyone else binds it to at least one project they edit (its responsible, the chief over its unit). A material bound to projects is read by their people only — an open project's circle and its unit's department, a closed project's circle alone. Check list_materials first so the same material isn't created twice."+writeNote,
			func(ctx context.Context, in createMaterialIn) Envelope {
				return t.CreateMaterial(ctx, CreateMaterialIn(in))
			}),
		def("update_material", "Change a material's title, summary, category or content; omitted fields stay. markdown replaces the whole content, so read it with get_material first and send it back complete. Needs edit rights on one of its projects, or a system admin."+writeNote,
			func(ctx context.Context, in updateMaterialIn) Envelope {
				return t.UpdateMaterial(ctx, UpdateMaterialIn(in))
			}),
		def("link_material", "Bind a material to another project, or take it off one with unlink. Binding needs a claim on the material (a system admin, its author, or an editor of a project it already serves) and edit rights on the target project; unbinding needs edit rights on that project."+writeNote,
			func(ctx context.Context, in linkMaterialIn) Envelope {
				return t.LinkMaterial(ctx, in.ID, in.Project, in.Unlink)
			}),
	}
}
