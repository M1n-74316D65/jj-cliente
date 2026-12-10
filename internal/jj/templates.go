package jj

// ListTemplate returns the jj log template for the given Jujutsu version.
// Each revision line is prefixed with U+001F (\x1f) so graphed `jj log`
// output cleanly separates 2D graph gutters and elided continuation lines
// from the single-line JSON commit payload.
func ListTemplate(v Version) string {
	_ = v
	return `"\x1f{" ++ ` +
		`"\"commit_id\":" ++ json(commit_id) ++ ` +
		`",\"change_id\":" ++ json(change_id) ++ ` +
		`",\"change_offset\":" ++ if(divergent || hidden, json(change_offset), "null") ++ ` +
		`",\"parents\":" ++ json(parents.map(|p| p.commit_id())) ++ ` +
		`",\"subject\":" ++ json(description.first_line()) ++ ` +
		`",\"author\":" ++ json(author) ++ ` +
		`",\"change_short\":" ++ json(change_id.shortest(8)) ++ ` +
		`",\"commit_short\":" ++ json(commit_id.shortest(8)) ++ ` +
		`",\"local_bookmarks\":[" ++ local_bookmarks.map(|b| ` + commitRefJSONExpr("b") + `).join(",") ++ "]" ++ ` +
		`",\"remote_bookmarks\":[" ++ remote_bookmarks.map(|b| ` + commitRefJSONExpr("b") + `).join(",") ++ "]" ++ ` +
		`",\"tags\":" ++ json(tags) ++ ` +
		`",\"working_copies\":" ++ json(working_copies.map(|w| w.name())) ++ ` +
		`",\"empty\":" ++ json(empty) ++ ` +
		`",\"conflict\":" ++ json(conflict) ++ ` +
		`",\"immutable\":" ++ json(immutable) ++ ` +
		`",\"wc\":" ++ json(current_working_copy) ++ ` +
		`",\"divergent\":" ++ json(divergent) ++ ` +
		`",\"hidden\":" ++ json(hidden) ++ ` +
		`",\"root\":" ++ json(root) ++ ` +
		`",\"parents_conflict\":" ++ json(parents.any(|p| p.conflict())) ++ ` +
		`"}\n"`
}

// DetailsTemplate returns the jj log/show template for inspecting full commit
// details, including the full multiline description, committer, and lazily
// evaluated cryptographic signature metadata.
func DetailsTemplate(v Version) string {
	_ = v
	return `"{" ++ ` +
		`"\"commit_id\":" ++ json(commit_id) ++ ` +
		`",\"change_id\":" ++ json(change_id) ++ ` +
		`",\"change_offset\":" ++ if(divergent || hidden, json(change_offset), "null") ++ ` +
		`",\"parents\":" ++ json(parents.map(|p| p.commit_id())) ++ ` +
		`",\"subject\":" ++ json(description.first_line()) ++ ` +
		`",\"description\":" ++ json(description) ++ ` +
		`",\"author\":" ++ json(author) ++ ` +
		`",\"committer\":" ++ json(committer) ++ ` +
		`",\"signature\":" ++ if(signature, "{\"status\":" ++ json(signature.status()) ++ ",\"key\":" ++ json(signature.key()) ++ ",\"display\":" ++ json(signature.display()) ++ "}", "null") ++ ` +
		`",\"change_short\":" ++ json(change_id.shortest(8)) ++ ` +
		`",\"commit_short\":" ++ json(commit_id.shortest(8)) ++ ` +
		`",\"local_bookmarks\":[" ++ local_bookmarks.map(|b| ` + commitRefJSONExpr("b") + `).join(",") ++ "]" ++ ` +
		`",\"remote_bookmarks\":[" ++ remote_bookmarks.map(|b| ` + commitRefJSONExpr("b") + `).join(",") ++ "]" ++ ` +
		`",\"tags\":" ++ json(tags) ++ ` +
		`",\"working_copies\":" ++ json(working_copies.map(|w| w.name())) ++ ` +
		`",\"empty\":" ++ json(empty) ++ ` +
		`",\"conflict\":" ++ json(conflict) ++ ` +
		`",\"immutable\":" ++ json(immutable) ++ ` +
		`",\"wc\":" ++ json(current_working_copy) ++ ` +
		`",\"divergent\":" ++ json(divergent) ++ ` +
		`",\"hidden\":" ++ json(hidden) ++ ` +
		`",\"root\":" ++ json(root) ++ ` +
		`",\"parents_conflict\":" ++ json(parents.any(|p| p.conflict())) ++ ` +
		`",\"mine\":" ++ json(mine) ++ ` +
		`"}\n"`
}

// FilesTemplate returns the jj log template emitting per-file diff metadata
// as NDJSON from `diff.files()`.
func FilesTemplate(v Version) string {
	_ = v
	return `diff.files().map(|f| json({` +
		`"path" => f.path(),` +
		`"status" => f.status(),` +
		`"source_path" => f.source().path(),` +
		`"conflict" => f.target().conflict(),` +
		`"conflict_side_count" => f.target().conflict_side_count(),` +
		`"file_type" => if(f.status() == "removed", f.source().file_type(), f.target().file_type()),` +
		`"executable" => if(f.status() == "removed", f.source().executable(), f.target().executable())` +
		`}) ++ "\n").join("")`
}

// ConflictedFilesTemplate returns the jj log template emitting per-file
// metadata as NDJSON from `self.conflicted_files()` so unresolved merge or
// rebased commits expose all conflicted entries even when diff.files() is empty.
func ConflictedFilesTemplate(v Version) string {
	_ = v
	return `self.conflicted_files().map(|c| json({` +
		`"path" => c.path(),` +
		`"status" => "conflict",` +
		`"source_path" => c.path(),` +
		`"conflict" => c.conflict(),` +
		`"conflict_side_count" => c.conflict_side_count(),` +
		`"file_type" => c.file_type(),` +
		`"executable" => c.executable()` +
		`}) ++ "\n").join("")`
}

// BookmarkTemplate returns the `jj bookmark list` NDJSON template.
func BookmarkTemplate(v Version) string {
	_ = v
	return commitRefJSONExpr("self") + ` ++ "\n"`
}

// OpLogTemplate returns the `jj op log --no-graph` NDJSON template.
func OpLogTemplate(v Version) string {
	_ = v
	return `json(self) ++ "\n"`
}

// EvologTemplate returns the `jj evolog --no-graph` NDJSON template including
// commit, nullable operation, predecessor IDs, and Git-format inter_diff.
func EvologTemplate(v Version) string {
	_ = v
	return `"{\"commit\":" ++ json(commit) ++ ` +
		`",\"operation\":" ++ json(operation) ++ ` +
		`",\"predecessors\":" ++ json(predecessors.map(|p| p.commit_id())) ++ ` +
		`",\"inter_diff\":" ++ json(stringify(self.inter_diff().git())) ++ ` +
		`"}\n"`
}

// AnnotateTemplate returns the `jj file annotate -T` NDJSON template emitting
// commit, change, author, hunk boundary metadata, and line content.
func AnnotateTemplate(v Version) string {
	_ = v
	return `json({` +
		`"commit_id" => commit.commit_id(),` +
		`"change_id" => commit.change_id(),` +
		`"change_short" => commit.change_id().shortest(8),` +
		`"author" => commit.author(),` +
		`"line_number" => line_number,` +
		`"original_line_number" => original_line_number,` +
		`"first_line_in_hunk" => first_line_in_hunk,` +
		`"hunk_index" => hunk_index,` +
		`"content" => stringify(content)` +
		`}) ++ "\n"`
}

func commitRefJSONExpr(refVar string) string {
	return `json(` + refVar + `).remove_suffix("}") ++ ` +
		`",\"conflict\":" ++ json(` + refVar + `.conflict()) ++ ` +
		`",\"present\":" ++ json(` + refVar + `.present()) ++ ` +
		`",\"tracked\":" ++ json(` + refVar + `.tracked()) ++ ` +
		`",\"synced\":" ++ json(` + refVar + `.synced()) ++ ` +
		`",\"ahead_count\":" ++ if(` + refVar + `.remote() && ` + refVar + `.tracked() && ` + refVar + `.present() && ` + refVar + `.tracking_present(), json(` + refVar + `.tracking_ahead_count().exact()), "null") ++ ` +
		`"}"`
}
