import Foundation
import SwiftUI
import UIKit

// MARK: - Activity Summary Formatting Helpers

public func formatActivitySummaryText(_ summary: ActivitySummary, localeTag: String) -> String {
    let hasCmd = summary.commandCount > 0
    let hasTool = summary.toolCount > 0
    let hasEdit = summary.editedFileCount > 0

    let cmdNoun = hasCmd ? skeinTr(localeTag, summary.commandCount == 1 ? SkeinStr.timeline_activity_commands_noun_one : SkeinStr.timeline_activity_commands_noun_other, summary.commandCount) : ""
    let toolNoun = hasTool ? skeinTr(localeTag, summary.toolCount == 1 ? SkeinStr.timeline_activity_tools_noun_one : SkeinStr.timeline_activity_tools_noun_other, summary.toolCount) : ""
    let editNoun = hasEdit ? skeinTr(localeTag, summary.editedFileCount == 1 ? SkeinStr.timeline_activity_files_noun_one : SkeinStr.timeline_activity_files_noun_other, summary.editedFileCount) : ""

    if hasCmd && hasTool && hasEdit {
        return skeinTr(localeTag, SkeinStr.timeline_activity_cmd_tool_edit, cmdNoun, toolNoun, editNoun)
    }
    if hasCmd && hasTool {
        return skeinTr(localeTag, SkeinStr.timeline_activity_cmd_tool, cmdNoun, toolNoun)
    }
    if hasCmd && hasEdit {
        return skeinTr(localeTag, SkeinStr.timeline_activity_cmd_edit, cmdNoun, editNoun)
    }
    if hasTool && hasEdit {
        return skeinTr(localeTag, SkeinStr.timeline_activity_tool_edit, toolNoun, editNoun)
    }
    if hasCmd {
        return skeinTr(localeTag, SkeinStr.timeline_activity_ran_commands, cmdNoun)
    }
    if hasTool {
        return skeinTr(localeTag, SkeinStr.timeline_activity_used_tools, toolNoun)
    }
    if hasEdit {
        return skeinTr(localeTag, SkeinStr.timeline_activity_edited_files, editNoun)
    }
    if summary.subagentCount > 0 {
        let subNoun = skeinTr(localeTag, summary.subagentCount == 1 ? SkeinStr.timeline_activity_subagents_noun_one : SkeinStr.timeline_activity_subagents_noun_other, summary.subagentCount)
        return skeinTr(localeTag, SkeinStr.timeline_activity_ran_subagents, subNoun)
    }
    let total = max(summary.totalCount, summary.items.count)
    if total == 1 { return skeinTr(localeTag, SkeinStr.timeline_activity_fallback_call_single) }
    if total > 1 { return skeinTr(localeTag, SkeinStr.timeline_activity_fallback_calls, total) }
    return ""
}

public func buildActivitySummaryFromToolCalls(_ toolCalls: [ToolCallState], pinnedSubagents: [WorkLogPayload] = []) -> ActivitySummary {
    guard !toolCalls.isEmpty || !pinnedSubagents.isEmpty else {
        return ActivitySummary()
    }

    var items: [ActivityItem] = []
    items.reserveCapacity(toolCalls.count + pinnedSubagents.count)
    var indexByTurnAndID: [String: Int] = [:]
    var unkeyedByID: [String: Int] = [:]
    var latestByID: [String: Int] = [:]
    var rawTCByIdx: [Int: ToolCallState] = [:]
    var rawWLsByIdx: [Int: [WorkLogPayload]] = [:]

    func activityKey(_ turnID: String, _ id: String) -> String {
        turnID + "\u{0}" + id
    }

    func lookupActivityIdx(_ turnID: String, _ id: String) -> Int {
        guard !id.isEmpty else { return -1 }
        if !turnID.isEmpty {
            if let idx = indexByTurnAndID[activityKey(turnID, id)] { return idx }
            if let idx = unkeyedByID[id] { return idx }
            return -1
        }
        if let idx = unkeyedByID[id] { return idx }
        if let idx = latestByID[id] { return idx }
        return -1
    }

    func recordActivityIdx(_ turnID: String, _ id: String, _ idx: Int) {
        guard !id.isEmpty else { return }
        latestByID[id] = idx
        if !turnID.isEmpty {
            indexByTurnAndID[activityKey(turnID, id)] = idx
            if unkeyedByID[id] == idx {
                unkeyedByID.removeValue(forKey: id)
            }
        } else {
            unkeyedByID[id] = idx
        }
    }

    for (i, tc) in toolCalls.enumerated() {
        var id = tc.toolCallId.trimmingCharacters(in: .whitespacesAndNewlines)
        if id.isEmpty { id = "tc-\(tc.seq)-\(i)" }
        let turnID = tc.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cat = activityClassifyCategory(kind: tc.kind, name: tc.name)
        let status = activityNormalizeStatus(tc.status)
        let cmd = cat == ProtocolConstants.activityCategoryCommand ? activityExtractCommand(tc.input) : ""
        let (locs, paths) = activityMergeLocationsAndPaths(tc.locations, [])
        let title = activityBuildToolTitle(cat: cat, name: tc.name, cmd: cmd, input: tc.input, locs: locs, paths: paths)
        let inputPreview = activityFormatInputPreview(tc.input, maxRunes: 1600)
        let durMs = activityDurationMs(start: tc.timestamp, end: tc.updatedAt)

        let item = ActivityItem(
            id: id,
            turnId: turnID,
            seq: tc.seq,
            category: cat,
            accessKind: activityClassifyAccessKind(kind: tc.kind, name: tc.name, category: cat),
            kind: activityNormalizeKind(tc.kind, category: cat),
            name: tc.name.trimmingCharacters(in: .whitespacesAndNewlines),
            title: title,
            command: cmd,
            summary: tc.locations.first?.formatCompact() ?? "",
            inputText: inputPreview,
            output: activityFormatOutputPreview(tc.output, maxRunes: 2400),
            locations: locs,
            filePaths: paths,
            additions: max(0, tc.additions),
            deletions: max(0, tc.deletions),
            status: status,
            approvalDecision: tc.approvalDecision.trimmingCharacters(in: .whitespacesAndNewlines),
            active: activityIsStatusActive(status),
            startedAt: tc.timestamp,
            updatedAt: tc.updatedAt,
            durationMs: durMs
        )

        let existingIdx = lookupActivityIdx(turnID, id)
        if existingIdx >= 0 {
            items[existingIdx] = activityMergeItems(items[existingIdx], item)
            recordActivityIdx(items[existingIdx].turnId, id, existingIdx)
            var prevTC = rawTCByIdx[existingIdx] ?? ToolCallState()
            if prevTC.input == nil && tc.input != nil { prevTC.input = tc.input }
            if !tc.output.isEmpty { prevTC.output = tc.output }
            if prevTC.name.isEmpty && !tc.name.isEmpty { prevTC.name = tc.name }
            if prevTC.kind.isEmpty && !tc.kind.isEmpty { prevTC.kind = tc.kind }
            let oldMs = activityNonZeroTimestampMs(prevTC.updatedAt) ?? 0
            if let newMs = activityNonZeroTimestampMs(tc.updatedAt), newMs > oldMs {
                prevTC.updatedAt = tc.updatedAt
            } else if prevTC.updatedAt.isEmpty {
                prevTC.updatedAt = tc.updatedAt
            }
            rawTCByIdx[existingIdx] = prevTC
        } else {
            let idx = items.count
            recordActivityIdx(turnID, id, idx)
            items.append(item)
            rawTCByIdx[idx] = tc
        }
    }

    for (i, wl) in pinnedSubagents.enumerated() {
        let rawId = wl.entryId.trimmingCharacters(in: .whitespacesAndNewlines)
        let wlTurnID = wl.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
        var matchedIdx = -1
        let id: String
        if !rawId.isEmpty {
            matchedIdx = lookupActivityIdx(wlTurnID, rawId)
            id = rawId
        } else {
            id = "wl-\(i)"
        }

        var wlCat = activityClassifyCategory(kind: wl.kind, name: wl.title)
        if wl.subagent != nil {
            wlCat = ProtocolConstants.activityCategorySubagent
        }
        let wlStatus = activityNormalizeStatus(wl.status)
        let wlTitle = activityCleanSingleLine(wl.title, maxRunes: 160)
        let wlSummary = activityCleanSingleLine(wl.summary, maxRunes: 160)

        if matchedIdx >= 0 {
            var existing = items[matchedIdx]
            if existing.turnId.isEmpty && !wlTurnID.isEmpty {
                existing.turnId = wlTurnID
                recordActivityIdx(existing.turnId, id, matchedIdx)
            }
            if wlCat == ProtocolConstants.activityCategorySubagent ||
                (existing.category == ProtocolConstants.activityCategoryTool && wlCat != ProtocolConstants.activityCategoryTool && !activityIsFollowUpToolName(existing.name)) {
                existing.category = wlCat
                existing.kind = activityNormalizeKind(wl.kind, category: wlCat)
            }
            let (locs, paths) = activityMergeLocationsAndPaths(existing.locations, wl.filePaths)
            existing.locations = locs
            existing.filePaths = paths
            if wl.additions > existing.additions { existing.additions = wl.additions }
            if wl.deletions > existing.deletions { existing.deletions = wl.deletions }
            if let sm = wl.subagent, sm.durationMs > 0 { existing.durationMs = sm.durationMs }
            if !wlSummary.isEmpty && (existing.summary.isEmpty || (wl.subagent != nil && !activityIsStatusActive(wlStatus))) {
                existing.summary = wlSummary
            }
            if existing.category == ProtocolConstants.activityCategoryCommand && existing.command.isEmpty && !wlTitle.isEmpty && !activityIsGenericCommandTitle(wlTitle) {
                existing.command = wl.title.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            existing.title = activityChoosePreferredTitle(existing, wlTitle)
            existing.status = activityMergeStatus(existing.status, wlStatus)
            existing.active = activityIsStatusActive(existing.status)
            existing.accessKind = activityClassifyAccessKind(kind: existing.kind, name: existing.name, category: existing.category)
            items[matchedIdx] = existing
            rawWLsByIdx[matchedIdx, default: []].append(wl)
            continue
        }

        let (locs, paths) = activityMergeLocationsAndPaths([], wl.filePaths)
        let cmd = (wlCat == ProtocolConstants.activityCategoryCommand && !wlTitle.isEmpty && !activityIsGenericCommandTitle(wlTitle))
            ? wl.title.trimmingCharacters(in: .whitespacesAndNewlines)
            : ""
        var title = wlTitle
        if title.isEmpty {
            title = activityFallbackFilesTitle(paths, fallback: wl.kind.trimmingCharacters(in: .whitespacesAndNewlines))
        }
        if title.isEmpty { title = id }
        let durMs = (wl.subagent?.durationMs ?? 0) > 0 ? (wl.subagent?.durationMs ?? 0) : 0
        let item = ActivityItem(
            id: id,
            turnId: wlTurnID,
            seq: wl.seq,
            category: wlCat,
            accessKind: activityClassifyAccessKind(kind: wl.kind, name: "", category: wlCat),
            kind: activityNormalizeKind(wl.kind, category: wlCat),
            name: wl.title.trimmingCharacters(in: .whitespacesAndNewlines),
            title: title,
            command: cmd,
            summary: wlSummary,
            locations: locs,
            filePaths: paths,
            additions: max(0, wl.additions),
            deletions: max(0, wl.deletions),
            status: wlStatus,
            active: activityIsStatusActive(wlStatus),
            durationMs: durMs
        )
        let idx = items.count
        if !id.isEmpty {
            recordActivityIdx(wlTurnID, id, idx)
        }
        items.append(item)
        rawWLsByIdx[idx, default: []].append(wl)
    }

    activityFinalizeCollabPostPass(items: &items, rawTCByIdx: rawTCByIdx, rawWLsByIdx: rawWLsByIdx)

    for i in items.indices {
        items[i].accessKind = activityClassifyAccessKind(kind: items[i].kind, name: items[i].name, category: items[i].category)
    }

    var cmdCount = 0
    var toolCount = 0
    var subagentCount = 0
    var totalCount = 0
    var activeCount = 0
    var activeCmdCount = 0
    var failedCount = 0
    var seenEdited = Set<String>()
    var editedFiles: [String] = []
    var unkeyedEdits = 0

    for it in items {
        let isLinkedFollowUp = it.collab?.kind == ProtocolConstants.collabKindFollowup &&
            !(it.collab?.linkedItemId.isEmpty ?? true)
        if isLinkedFollowUp { continue }

        totalCount += 1
        if it.active {
            activeCount += 1
            if it.category == ProtocolConstants.activityCategoryCommand {
                activeCmdCount += 1
            }
        }
        if it.status == "failed" {
            failedCount += 1
        }
        switch it.category {
        case ProtocolConstants.activityCategoryCommand:
            cmdCount += 1
        case ProtocolConstants.activityCategorySubagent:
            if it.collab == nil || it.collab?.kind != ProtocolConstants.collabKindFollowup {
                subagentCount += 1
            }
        case ProtocolConstants.activityCategoryEdit:
            var addedAnyPath = false
            for fp in it.filePaths {
                let norm = activityNormalizePathKey(fp)
                if norm.isEmpty { continue }
                addedAnyPath = true
                if !seenEdited.contains(norm) {
                    seenEdited.insert(norm)
                    editedFiles.append(fp)
                }
            }
            if !addedAnyPath {
                unkeyedEdits += 1
            }
        default:
            toolCount += 1
        }
    }

    return ActivitySummary(
        commandCount: cmdCount,
        toolCount: toolCount,
        editedFileCount: editedFiles.count + unkeyedEdits,
        subagentCount: subagentCount,
        totalCount: totalCount,
        activeCount: activeCount,
        activeCommandCount: activeCmdCount,
        failedCount: failedCount,
        editedFiles: editedFiles,
        items: items
    )
}

// MARK: - Activity Summary & Subagent Collab Normalization (Go Layer 1 Parity)

private let activityReProgressLine = try? NSRegularExpression(
    pattern: #"^(running\s+(agent|background\s+task)\b|spawned\b|\[progress\]\s*)"#,
    options: [.caseInsensitive]
)
private let activityReAsyncNoticeLine = try? NSRegularExpression(
    pattern: #"^(the\s+subagent\s+(will\s+send\s+you\s+a\s+message|is\s+running\s+in\s+the\s+background|runs\s+asynchronously)\b|do\s+not\s+poll\b|you\s+will\s+be\s+notified\b)"#,
    options: [.caseInsensitive]
)
private let activityReConversationIDKV = try? NSRegularExpression(
    pattern: #""conversation_?id"\s*:\s*"([^"]+)""#,
    options: [.caseInsensitive]
)
private let activityReMarkdownHeading = try? NSRegularExpression(pattern: #"^#{1,4}\s+(.+?)\s*#*$"#)
private let activityReAllCapsLabelOnly = try? NSRegularExpression(pattern: #"^([A-Z][A-Z0-9 _/-]{2,})[:：]\s*$"#)
private let activityReAllCapsLabelLine = try? NSRegularExpression(pattern: #"^([A-Z][A-Z0-9 _/-]{3,})[:：]\s+(.+)$"#)
private let activityReKnownLabelOnly = try? NSRegularExpression(
    pattern: #"^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s*$"#,
    options: [.caseInsensitive]
)
private let activityReKnownLabelLine = try? NSRegularExpression(
    pattern: #"^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s+(.+)$"#,
    options: [.caseInsensitive]
)
private let activityReTaskHeading = try? NSRegularExpression(pattern: #"^(task|goal|objective|任务|目标|需求)"#, options: [.caseInsensitive])
private let activityReGreetingOnly = try? NSRegularExpression(pattern: #"^(hi|hello|hey|你好|您好)[\s,!！，。.]*$"#, options: [.caseInsensitive])
private let activityReGreetingPrefix = try? NSRegularExpression(pattern: #"^(hi|hello|hey|你好|您好)[\s,!！，]+"#, options: [.caseInsensitive])
private let activityReRoleBoilerplate = try? NSRegularExpression(pattern: #"^you are\s+"#, options: [.caseInsensitive])
private let activityCollabMonogramStops: Set<String> = [
    "the", "a", "an", "of", "for", "and", "to", "in", "on", "with", "agent", "subagent", "sa"
]
private let activityCollabMetaOnlyKeys: Set<String> = [
    "conversationid", "conversation_id", "role", "typename", "type_name",
    "status", "model", "workspace", "agent_id", "id"
]

private func activityRegexMatches(_ re: NSRegularExpression?, _ s: String) -> Bool {
    guard let re else { return false }
    return re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)) != nil
}

private func activityRegexGroup(_ re: NSRegularExpression?, _ s: String, index: Int) -> String? {
    guard let re,
          let m = re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)),
          m.numberOfRanges > index,
          let r = Range(m.range(at: index), in: s) else {
        return nil
    }
    return String(s[r])
}

private func activityRegexReplace(_ re: NSRegularExpression?, _ s: String, with template: String) -> String {
    guard let re else { return s }
    return re.stringByReplacingMatches(in: s, range: NSRange(s.startIndex..., in: s), withTemplate: template)
}

private func activityNormalizeToolBaseName(_ name: String) -> String {
    var s = name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if let idx = s.lastIndex(where: { $0 == ":" || $0 == "/" || $0 == "\\" }) {
        let next = s.index(after: idx)
        if next < s.endIndex {
            s = String(s[next...])
        }
    }
    return s
}

private func activityIsFollowUpToolName(_ name: String) -> Bool {
    let base = activityNormalizeToolBaseName(name)
    if base == "send_message" { return true }
    if base.hasPrefix("run ") {
        return String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines) == "send_message"
    }
    return false
}

private func activityIsSubagentSpawnToolName(_ name: String) -> Bool {
    let base = activityNormalizeToolBaseName(name)
    switch base {
    case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
        return true
    default:
        break
    }
    if base.hasPrefix("run ") {
        switch String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines) {
        case "subagent", "invoke_subagent", "spawn_agent", "sub_agent", "dispatch_agent":
            return true
        default:
            break
        }
    }
    return false
}

private func activityIsGenericCollabName(_ s: String) -> Bool {
    var base = activityNormalizeToolBaseName(s)
    if base.hasPrefix("run ") {
        base = String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines)
    }
    switch base {
    case "", "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
         "task", "agent", "sub_agent", "delegate", "dispatch_agent", "collab_agent", "tool":
        return true
    default:
        return false
    }
}

private func activityIsStatusActive(_ status: String) -> Bool {
    switch status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "running", "in_progress", "pending":
        return true
    default:
        return false
    }
}

private func activityNormalizeStatus(_ status: String) -> String {
    let s = status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    switch s {
    case "", "running", "in_progress": return "running"
    case "pending", "queued": return "pending"
    case "done", "completed", "ok", "succeeded", "success": return "done"
    case "failed", "error", "cancelled", "canceled", "aborted", "denied": return "failed"
    default: return s
    }
}

private func activityMergeStatus(_ a: String, _ b: String) -> String {
    let na = activityNormalizeStatus(a)
    let nb = activityNormalizeStatus(b)
    if na == "failed" || nb == "failed" { return "failed" }
    if na == "done" || nb == "done" { return "done" }
    if na == "running" || nb == "running" { return "running" }
    return nb.isEmpty ? na : nb
}

private func activityClassifyCategory(kind: String, name: String) -> String {
    switch kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "subagent", "agent", "collab_agent":
        return ProtocolConstants.activityCategorySubagent
    case "command", "execute", "shell", "bash", "terminal":
        return ProtocolConstants.activityCategoryCommand
    case "edit", "write", "patch", "delete", "create", "file_edit", "file_change":
        return ProtocolConstants.activityCategoryEdit
    case "read", "search", "mcp", "web_search", "fetch", "think", "handoff":
        return ProtocolConstants.activityCategoryTool
    default:
        break
    }

    let base = activityNormalizeToolBaseName(name)
    switch base {
    case "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
         "exec", "execute", "run_command", "run_shell_command", "terminal", "run_tests":
        return ProtocolConstants.activityCategoryCommand
    case "edit", "edit_file", "write", "write_file", "write_to_file",
         "apply_patch", "patch", "str_replace", "replace_file_content",
         "multi_replace_file_content", "create_file", "delete_file", "remove_file":
        return ProtocolConstants.activityCategoryEdit
    case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
        return ProtocolConstants.activityCategorySubagent
    default:
        return activityIsSubagentSpawnToolName(name)
            ? ProtocolConstants.activityCategorySubagent
            : ProtocolConstants.activityCategoryTool
    }
}

private func activityClassifyAccessKind(kind: String, name: String, category: String) -> String {
    let cat = category.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    let k = kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    let base = activityNormalizeToolBaseName(name)

    if cat == ProtocolConstants.activityCategorySubagent { return ProtocolConstants.activityAccessSubagent }
    switch k {
    case "subagent", "agent", "collab_agent":
        return ProtocolConstants.activityAccessSubagent
    case "command", "execute", "exec", "bash", "shell", "terminal", "run_command", "run_shell_command":
        return ProtocolConstants.activityAccessExecute
    case "edit", "write", "patch", "apply_patch", "create", "delete", "file_edit", "file_change",
         "rm", "mv", "rename", "mkdir", "remove":
        return ProtocolConstants.activityAccessWrite
    default:
        break
    }
    if cat == ProtocolConstants.activityCategoryCommand { return ProtocolConstants.activityAccessExecute }
    if cat == ProtocolConstants.activityCategoryEdit { return ProtocolConstants.activityAccessWrite }

    switch base {
    case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
        return ProtocolConstants.activityAccessSubagent
    case "command", "execute", "exec", "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
         "terminal", "run_command", "run_shell_command", "run_tests":
        return ProtocolConstants.activityAccessExecute
    case "edit", "edit_file", "write", "write_file", "write_to_file",
         "patch", "apply_patch", "str_replace", "replace_file_content", "multi_replace_file_content",
         "create", "create_file", "delete", "delete_file", "remove", "remove_file",
         "rm", "mv", "move", "move_file", "rename", "rename_file", "mkdir", "make_directory":
        return ProtocolConstants.activityAccessWrite
    case "read", "read_file", "search", "grep", "grep_search", "glob", "find", "find_by_name",
         "list", "list_dir", "ls", "view", "view_file", "fetch", "web", "web_search", "search_web",
         "inspect", "think", "mcp":
        return ProtocolConstants.activityAccessRead
    default:
        switch activityClassifyCategory(kind: kind, name: name) {
        case ProtocolConstants.activityCategorySubagent: return ProtocolConstants.activityAccessSubagent
        case ProtocolConstants.activityCategoryCommand: return ProtocolConstants.activityAccessExecute
        case ProtocolConstants.activityCategoryEdit: return ProtocolConstants.activityAccessWrite
        default: return ProtocolConstants.activityAccessRead
        }
    }
}

private func activityNormalizeKind(_ rawKind: String, category: String) -> String {
    let k = rawKind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if k.isEmpty { return category }
    if k == "execute" { return "command" }
    return k
}

private func activityIsGenericCommandTitle(_ title: String) -> Bool {
    switch activityNormalizeToolBaseName(title) {
    case "", "bash", "shell", "sh", "zsh", "cmd", "pwsh", "powershell", "command", "execute", "run_command", "terminal":
        return true
    default:
        return false
    }
}

private func activityIsGenericEditTitle(_ title: String) -> Bool {
    switch activityNormalizeToolBaseName(title) {
    case "", "edit", "edit_file", "write", "write_file", "apply_patch", "patch", "file_edit", "file_change":
        return true
    default:
        return false
    }
}

private func activityCleanSingleLine(_ s: String, maxRunes: Int) -> String {
    let collapsed = s
        .components(separatedBy: .whitespacesAndNewlines)
        .filter { !$0.isEmpty }
        .joined(separator: " ")
    if maxRunes <= 0 { return collapsed }
    let scalars = Array(collapsed.unicodeScalars)
    guard scalars.count > maxRunes else { return collapsed }
    if maxRunes <= 1 { return "…" }
    return String(String.UnicodeScalarView(scalars.prefix(maxRunes - 1))).trimmingCharacters(in: .whitespaces) + "…"
}

private func activityNormalizePathKey(_ p: String) -> String {
    let clean = p.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/")
    guard !clean.isEmpty else { return "" }
    var standardized = (clean as NSString).standardizingPath
    if standardized == "." || standardized == "/" { return "" }
    if standardized.hasPrefix("./") { standardized = String(standardized.dropFirst(2)) }
    return standardized
}

private func activityMergeLocationsAndPaths(_ locs: [FileLocation], _ extraPaths: [String]) -> ([FileLocation], [String]) {
    var outLocs: [FileLocation] = []
    var outPaths: [String] = []
    var seenLoc = Set<String>()
    var seenPath = Set<String>()
    for loc in locs {
        let p = loc.path.trimmingCharacters(in: .whitespacesAndNewlines)
        if p.isEmpty { continue }
        let norm = activityNormalizePathKey(p)
        let locKey = "\(norm):\(loc.startLine):\(loc.endLine)"
        if !seenLoc.contains(locKey) {
            seenLoc.insert(locKey)
            outLocs.append(FileLocation(path: p, startLine: loc.startLine, endLine: loc.endLine))
        }
        if !norm.isEmpty && !seenPath.contains(norm) {
            seenPath.insert(norm)
            outPaths.append(p)
        }
    }
    for raw in extraPaths {
        let p = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let norm = activityNormalizePathKey(p)
        if norm.isEmpty || seenPath.contains(norm) { continue }
        seenPath.insert(norm)
        outPaths.append(p)
    }
    return (outLocs, outPaths)
}

private func activityFallbackFilesTitle(_ paths: [String], fallback: String) -> String {
    guard !paths.isEmpty else { return fallback }
    var bases: [String] = []
    for p in paths {
        let clean = p.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/")
        guard !clean.isEmpty else { continue }
        let base = (clean as NSString).lastPathComponent
        if !base.isEmpty { bases.append(base) }
        if bases.count == 3 { break }
    }
    if bases.isEmpty { return fallback }
    if paths.count > bases.count {
        return "\(bases.joined(separator: ", ")) +\(paths.count - bases.count)"
    }
    return bases.joined(separator: ", ")
}

private func activityJSONValueToAny(_ v: JSONValue) -> Any {
    switch v {
    case .string(let s): return s
    case .number(let n): return n
    case .int64(let i): return i
    case .bool(let b): return b
    case .null: return NSNull()
    case .array(let a): return a.map(activityJSONValueToAny)
    case .object(let o):
        var dict: [String: Any] = [:]
        dict.reserveCapacity(o.count)
        for (k, val) in o { dict[k] = activityJSONValueToAny(val) }
        return dict
    }
}

private func activityJSONValueObject(_ v: JSONValue?) -> [String: Any]? {
    guard let v, case .object(let o) = v else { return nil }
    var dict: [String: Any] = [:]
    dict.reserveCapacity(o.count)
    for (k, val) in o { dict[k] = activityJSONValueToAny(val) }
    return dict
}

private func activityExtractCommand(_ input: JSONValue?) -> String {
    guard let obj = activityJSONValueObject(input) else { return "" }
    for key in ["command", "cmd", "CommandLine", "command_line", "script"] {
        if let s = obj[key] as? String {
            let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty { return trimmed }
        }
    }
    if let argv = obj["argv"] as? [Any], !argv.isEmpty {
        let parts = argv.compactMap { ($0 as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        if !parts.isEmpty { return parts.joined(separator: " ") }
    }
    return ""
}

private func activityExtractSearchQuery(_ input: JSONValue?) -> String {
    guard let obj = activityJSONValueObject(input) else { return "" }
    for key in ["query", "Query", "pattern", "regex", "search"] {
        if let s = obj[key] as? String {
            let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty { return trimmed }
        }
    }
    return ""
}

private func activityFormatInputPreview(_ input: JSONValue?, maxRunes: Int) -> String {
    guard let input else { return "" }
    if case .null = input { return "" }
    if let s = input.stringValue {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        return (t.isEmpty || t == "null" || t == "{}") ? "" : activityTruncateRunes(t, maxRunes: maxRunes)
    }
    let raw = input.toJSONString().trimmingCharacters(in: .whitespacesAndNewlines)
    if raw.isEmpty || raw == "null" || raw == "{}" { return "" }
    return activityTruncateRunes(raw, maxRunes: maxRunes)
}

private func activityFormatOutputPreview(_ raw: String, maxRunes: Int) -> String {
    let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return "" }
    return activityTruncateRunes(trimmed, maxRunes: maxRunes)
}

private func activityTruncateRunes(_ s: String, maxRunes: Int) -> String {
    guard maxRunes > 0 else { return s }
    let scalars = Array(s.unicodeScalars)
    guard scalars.count > maxRunes else { return s }
    return String(String.UnicodeScalarView(scalars.prefix(maxRunes))).trimmingCharacters(in: .whitespacesAndNewlines) + "…"
}

private func activityBuildToolTitle(
    cat: String,
    name: String,
    cmd: String,
    input: JSONValue?,
    locs: [FileLocation],
    paths: [String]
) -> String {
    let cleanName = name.trimmingCharacters(in: .whitespacesAndNewlines)
    switch cat {
    case ProtocolConstants.activityCategoryCommand:
        if !cmd.isEmpty { return activityCleanSingleLine(cmd, maxRunes: 160) }
    case ProtocolConstants.activityCategoryEdit:
        if !paths.isEmpty && activityIsGenericEditTitle(cleanName) {
            return activityFallbackFilesTitle(paths, fallback: cleanName)
        }
    default:
        let q = activityExtractSearchQuery(input)
        if !q.isEmpty && !cleanName.isEmpty {
            return activityCleanSingleLine(cleanName + " · " + q, maxRunes: 160)
        }
    }
    if !cleanName.isEmpty { return activityCleanSingleLine(cleanName, maxRunes: 160) }
    if let first = locs.first, !first.path.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        return (first.path.trimmingCharacters(in: .whitespacesAndNewlines) as NSString).lastPathComponent
    }
    return cat
}

private func activityChoosePreferredTitle(_ existing: ActivityItem, _ wlTitle: String) -> String {
    if wlTitle.isEmpty || wlTitle == existing.id { return existing.title }
    switch existing.category {
    case ProtocolConstants.activityCategoryCommand:
        if !existing.command.isEmpty { return activityCleanSingleLine(existing.command, maxRunes: 160) }
        return activityIsGenericCommandTitle(wlTitle) ? existing.title : wlTitle
    case ProtocolConstants.activityCategoryEdit:
        return activityIsGenericEditTitle(wlTitle) ? existing.title : wlTitle
    default:
        return wlTitle.caseInsensitiveCompare(existing.name) == .orderedSame ? existing.title : wlTitle
    }
}

private func activityNonZeroTimestampMs(_ iso: String) -> Int64? {
    let t = iso.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty || t.hasPrefix("0001-") { return nil }
    return parseIsoTimestampMs(t)
}

private func activityDurationMs(start: String, end: String) -> Int64 {
    guard let s = activityNonZeroTimestampMs(start), let u = activityNonZeroTimestampMs(end), u > s else { return 0 }
    return u - s
}

private func activityMergeItems(_ base: ActivityItem, _ incoming: ActivityItem) -> ActivityItem {
    var out = base
    if out.turnId.isEmpty { out.turnId = incoming.turnId }
    if out.seq == 0 { out.seq = incoming.seq }
    if out.name.isEmpty { out.name = incoming.name }
    if out.command.isEmpty { out.command = incoming.command }
    if out.summary.isEmpty { out.summary = incoming.summary }
    if out.inputText.isEmpty { out.inputText = incoming.inputText }
    if !incoming.output.isEmpty { out.output = incoming.output }
    if !incoming.title.isEmpty && (out.title.isEmpty || out.title == out.id) { out.title = incoming.title }
    let (locs, paths) = activityMergeLocationsAndPaths(out.locations + incoming.locations, out.filePaths + incoming.filePaths)
    out.locations = locs
    out.filePaths = paths
    out.additions = max(out.additions, incoming.additions)
    out.deletions = max(out.deletions, incoming.deletions)
    out.status = activityMergeStatus(out.status, incoming.status)
    out.active = activityIsStatusActive(out.status)
    if !incoming.approvalDecision.isEmpty { out.approvalDecision = incoming.approvalDecision }
    if !incoming.accessKind.isEmpty && (out.accessKind.isEmpty || out.accessKind == ProtocolConstants.activityAccessRead) {
        out.accessKind = incoming.accessKind
    }
    if let tsA = activityNonZeroTimestampMs(out.startedAt), let tsB = activityNonZeroTimestampMs(incoming.startedAt), tsB < tsA {
        out.startedAt = incoming.startedAt
    } else if out.startedAt.isEmpty {
        out.startedAt = incoming.startedAt
    }
    if let uA = activityNonZeroTimestampMs(out.updatedAt), let uB = activityNonZeroTimestampMs(incoming.updatedAt), uB > uA {
        out.updatedAt = incoming.updatedAt
    } else if out.updatedAt.isEmpty {
        out.updatedAt = incoming.updatedAt
    }
    if let s = activityNonZeroTimestampMs(out.startedAt), let u = activityNonZeroTimestampMs(out.updatedAt), u > s {
        out.durationMs = u - s
    } else if incoming.durationMs > out.durationMs {
        out.durationMs = incoming.durationMs
    }
    return out
}

private func activityCaseInsensitiveMap(_ raw: [String: Any]) -> [String: Any] {
    var ci: [String: Any] = [:]
    ci.reserveCapacity(raw.count)
    for (k, v) in raw where ci[k.lowercased()] == nil {
        ci[k.lowercased()] = v
    }
    return ci
}

private func activityParseCollabInputMap(_ input: JSONValue?, _ fallbackInputText: String) -> ([String: Any], [String: Any]) {
    if let obj = activityJSONValueObject(input), !obj.isEmpty {
        return (obj, activityCaseInsensitiveMap(obj))
    }
    let fb = fallbackInputText.trimmingCharacters(in: .whitespacesAndNewlines)
    if fb.hasPrefix("{"),
       let data = fb.data(using: .utf8),
       let obj = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
       !obj.isEmpty {
        return (obj, activityCaseInsensitiveMap(obj))
    }
    return ([:], [:])
}

private func activityLookupCollabField(_ raw: [String: Any], _ ci: [String: Any], _ keys: [String]) -> Any? {
    for k in keys where raw[k] != nil { return raw[k] }
    for k in keys where ci[k.lowercased()] != nil { return ci[k.lowercased()] }
    return nil
}

private func activityGetCollabString(_ raw: [String: Any], _ ci: [String: Any], _ keys: [String]) -> String {
    for k in keys {
        if let s = raw[k] as? String {
            let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty { return trimmed }
        }
    }
    for k in keys {
        if let s = ci[k.lowercased()] as? String {
            let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty { return trimmed }
        }
    }
    return ""
}

private func activityMapCollabTypeCode(_ raw: String) -> (code: String, rawOut: String) {
    let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty { return ("", "") }
    switch t.lowercased() {
    case "self", "default", "general", "generalist", "general-purpose", "general_purpose", "worker", "coding":
        return ("generalist", "")
    case "research", "researcher", "explore", "explorer", "scout":
        return ("research", "")
    case "image", "image-generator", "image_generator", "imagegen":
        return ("image", "")
    case "review", "reviewer", "code-reviewer", "code_reviewer", "audit", "auditor":
        return ("reviewer", "")
    default:
        return ("custom", t)
    }
}

private func activityMapCollabModelCode(_ raw: String) -> (code: String, rawOut: String) {
    let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty { return ("", "") }
    switch t.lowercased() {
    case "inherit", "same", "default": return ("same", "")
    case "pro": return ("pro", "")
    case "flash": return ("flash", "")
    case "flash_lite", "flash-lite", "flashlite": return ("flash_lite", "")
    default: return ("custom", t)
    }
}

private func activityMapCollabWorkspaceCode(_ raw: String) -> String {
    switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "inherit", "shared", "none": return "shared"
    case "branch": return "branch"
    case "share", "copy", "worktree": return "copy"
    default: return ""
    }
}

private func activityCleanDisplayName(_ s: String) -> String {
    let norm = s.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
    var firstLine = ""
    for line in norm.split(separator: "\n", omittingEmptySubsequences: false) {
        let t = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty { firstLine = t; break }
    }
    var out = activityCleanSingleLine(firstLine, maxRunes: 0)
    while out.hasSuffix(".") || out.hasSuffix("。") { out.removeLast() }
    out = out.trimmingCharacters(in: .whitespacesAndNewlines)
    let scalars = Array(out.unicodeScalars)
    return scalars.count > 40 ? String(String.UnicodeScalarView(scalars.prefix(40))) : out
}

private func activityFormatRoleDisplayName(_ role: String) -> String {
    let t = role.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !t.isEmpty else { return "" }
    let parts = t.split(whereSeparator: { $0 == "-" || $0 == "_" || $0.isWhitespace }).map(String.init)
    guard !parts.isEmpty else { return activityCleanDisplayName(t) }
    let titled = parts.map { part -> String in
        guard let first = part.first else { return part }
        return String(first).uppercased() + part.dropFirst()
    }
    return activityCleanDisplayName(titled.joined(separator: " "))
}

private func activityIsHanScalar(_ scalar: UnicodeScalar) -> Bool {
    switch scalar.value {
    case 0x4E00...0x9FFF, 0x3400...0x4DBF, 0x20000...0x2A6DF, 0xF900...0xFAFF:
        return true
    default:
        return false
    }
}

private func activityDeriveMonogram(displayName: String, nameSource: String, typeCode: String) -> String {
    if !displayName.isEmpty && nameSource != "description" {
        if displayName.unicodeScalars.contains(where: activityIsHanScalar) {
            var trimmed = displayName.trimmingCharacters(in: .whitespacesAndNewlines)
            for prefix in ["子代理", "负责", "子"] where trimmed.hasPrefix(prefix) {
                let rest = String(trimmed.dropFirst(prefix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
                if rest.unicodeScalars.contains(where: activityIsHanScalar) {
                    trimmed = rest
                    break
                }
            }
            if let han = trimmed.unicodeScalars.first(where: activityIsHanScalar) {
                return String(han)
            }
        }
        var tokens: [String] = []
        var cur = ""
        for ch in displayName {
            if ch.isLetter || ch.isNumber {
                cur.append(ch)
            } else if !cur.isEmpty {
                tokens.append(cur)
                cur = ""
            }
        }
        if !cur.isEmpty { tokens.append(cur) }
        let filtered = tokens.filter { !activityCollabMonogramStops.contains($0.lowercased()) }
        let use = filtered.isEmpty ? tokens : filtered
        if use.count >= 2, let c1 = use[0].first, let c2 = use[1].first {
            return (String(c1) + String(c2)).uppercased()
        }
        if let w = use.first, let c1 = w.first {
            let isTwoUpperASCII = w.unicodeScalars.count == 2 && w.unicodeScalars.allSatisfy { $0.value >= 65 && $0.value <= 90 }
            return isTwoUpperASCII ? w : String(c1).uppercased()
        }
    }
    switch typeCode {
    case "research": return "R"
    case "image": return "I"
    case "reviewer": return "C"
    case "generalist": return "G"
    default: return ""
    }
}

private func activityExtractSubTasks(_ raw: [String: Any], _ ci: [String: Any]) -> [CollabSubTask] {
    guard let arr = activityLookupCollabField(raw, ci, ["tasks", "Tasks"]) as? [Any] else { return [] }
    var out: [CollabSubTask] = []
    for elem in arr {
        guard let m = elem as? [String: Any], !m.isEmpty else { continue }
        let cim = activityCaseInsensitiveMap(m)
        let name = activityGetCollabString(m, cim, ["name", "id", "title"])
        let agent = activityGetCollabString(m, cim, ["agent", "type", "subagent_type", "agent_type", "role"])
        let task = activityGetCollabString(m, cim, ["task", "prompt", "description", "instructions"])
        if !name.isEmpty || !agent.isEmpty || !task.isEmpty {
            out.append(CollabSubTask(name: name, agent: agent, task: task))
        }
    }
    return out
}

private func activityInferSubTasksRawType(_ subTasks: [CollabSubTask]) -> String {
    guard !subTasks.isEmpty else { return "" }
    if subTasks.count == 1 { return subTasks[0].agent }
    var commonCode = ""
    var commonRaw = ""
    for st in subTasks {
        let ag = st.agent.trimmingCharacters(in: .whitespacesAndNewlines)
        if ag.isEmpty { continue }
        let code = activityMapCollabTypeCode(ag).code
        if commonCode.isEmpty {
            commonCode = code
            commonRaw = ag
        } else if commonCode != code {
            return "generalist"
        }
    }
    return commonRaw.isEmpty ? "generalist" : commonRaw
}

private func activitySynthesizeSubTasksBrief(_ ctxText: String, _ subTasks: [CollabSubTask]) -> String {
    var sb = ""
    let ctx = ctxText.trimmingCharacters(in: .whitespacesAndNewlines)
    if !ctx.isEmpty { sb += "## Context\n\(ctx)\n\n" }
    if subTasks.count == 1 && !subTasks[0].task.isEmpty {
        if !sb.isEmpty { sb += "## Task\n" }
        sb += subTasks[0].task
        return sb
    }
    sb += "## Task\n"
    for (idx, st) in subTasks.enumerated() {
        if idx > 0 { sb += "\n" }
        if !st.name.isEmpty && !st.task.isEmpty {
            sb += "- **\(st.name)**: \(st.task)"
        } else if !st.name.isEmpty {
            sb += "- \(st.name)"
        } else {
            sb += "- \(st.task)"
        }
    }
    return sb
}

private func activityNormalizeBriefText(_ s: String) -> String {
    s.replacingOccurrences(of: "\r\n", with: "\n")
        .replacingOccurrences(of: "\r", with: "\n")
        .trimmingCharacters(in: .whitespacesAndNewlines)
}

private func activityMatchBriefHeader(_ trimLine: String) -> (heading: String, inlineBody: String)? {
    guard !trimLine.isEmpty else { return nil }
    if let h = activityRegexGroup(activityReMarkdownHeading, trimLine, index: 1) {
        var heading = h.trimmingCharacters(in: .whitespacesAndNewlines)
        while heading.hasSuffix(":") || heading.hasSuffix("：") { heading.removeLast() }
        heading = heading.trimmingCharacters(in: .whitespacesAndNewlines)
        if !heading.isEmpty { return (heading, "") }
    }
    if let label = activityRegexGroup(activityReKnownLabelOnly, trimLine, index: 1) {
        return (label.trimmingCharacters(in: .whitespacesAndNewlines), "")
    }
    if let caps = activityRegexGroup(activityReAllCapsLabelOnly, trimLine, index: 1) {
        let upperCount = caps.unicodeScalars.filter { $0.value >= 65 && $0.value <= 90 }.count
        if upperCount >= 2 { return (caps.trimmingCharacters(in: .whitespacesAndNewlines), "") }
    }
    if let label = activityRegexGroup(activityReKnownLabelLine, trimLine, index: 1),
       let body = activityRegexGroup(activityReKnownLabelLine, trimLine, index: 2) {
        return (label.trimmingCharacters(in: .whitespacesAndNewlines), body.trimmingCharacters(in: .whitespacesAndNewlines))
    }
    if let label = activityRegexGroup(activityReAllCapsLabelLine, trimLine, index: 1),
       let body = activityRegexGroup(activityReAllCapsLabelLine, trimLine, index: 2) {
        let g1 = label.trimmingCharacters(in: .whitespacesAndNewlines)
        let upperCount = g1.unicodeScalars.filter { $0.value >= 65 && $0.value <= 90 }.count
        if upperCount >= 4 && g1.contains(" ") {
            return (g1, body.trimmingCharacters(in: .whitespacesAndNewlines))
        }
    }
    return nil
}

private func activityClassifyBriefSectionKind(_ heading: String, isFirst: Bool) -> String {
    let h = heading.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if h.isEmpty { return isFirst ? "task" : "other" }
    for tok in ["safety", "rule", "constraint", "guideline", "warning", "important", "do not", "forbidden", "must not", "never ", "boundary", "red line", "约束", "规则", "约定", "注意事项", "红线", "禁止", "严禁"] where h.contains(tok) {
        return "rules"
    }
    for tok in ["return", "deliver", "output", "report", "acceptance", "verif", "返回", "交付", "验收", "产出", "汇报"] where h.contains(tok) {
        return "deliverable"
    }
    for tok in ["background", "context", "ground truth", "current", "existing", "architecture", "现状", "背景", "上下文"] where h.contains(tok) {
        return "context"
    }
    for tok in ["task", "goal", "objective", "scope", "mission", "assignment", "requirement", "任务", "目标", "范围", "需求", "分工"] where h.contains(tok) {
        return "task"
    }
    return isFirst ? "task" : "other"
}

private func activityParseBriefSections(_ brief: String) -> [CollabBriefSection] {
    let trimmed = brief.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return [] }
    var rawSections: [(heading: String, body: String)] = []
    var curHeading = ""
    var curLines: [String] = []
    var inFence = false

    func flush() {
        let body = curLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        if !body.isEmpty {
            rawSections.append((curHeading, body))
        }
        curHeading = ""
        curLines = []
    }

    for line in trimmed.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
        let t = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix("```") || t.hasPrefix("~~~") {
            inFence.toggle()
            curLines.append(line)
            continue
        }
        if !inFence, let matched = activityMatchBriefHeader(t) {
            flush()
            curHeading = matched.heading
            if !matched.inlineBody.isEmpty {
                curLines.append(matched.inlineBody)
            }
            continue
        }
        curLines.append(line)
    }
    flush()

    return rawSections.enumerated().map { idx, sec in
        CollabBriefSection(
            kind: activityClassifyBriefSectionKind(sec.heading, isFirst: idx == 0),
            heading: sec.heading,
            body: sec.body
        )
    }
}

private func activityFirstSubstantiveSentence(_ text: String) -> String {
    let lines = text.replacingOccurrences(of: "\r\n", with: "\n")
        .split(separator: "\n", omittingEmptySubsequences: false)
        .map(String.init)
    var paras: [String] = []
    var cur: [String] = []
    var inFence = false

    func flush() {
        guard !cur.isEmpty else { return }
        let joined = activityCleanSingleLine(cur.joined(separator: " "), maxRunes: 0)
        cur = []
        if joined.isEmpty || activityRegexMatches(activityReGreetingOnly, joined) { return }
        paras.append(joined)
    }

    for rawLine in lines {
        var line = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
        if line.hasPrefix("```") || line.hasPrefix("~~~") { inFence.toggle(); flush(); continue }
        if inFence { continue }
        if line.isEmpty || line == "---" || line == "***" || line == "___" || line.hasPrefix("#") || activityRegexMatches(activityReGreetingOnly, line) {
            flush()
            continue
        }
        for prefix in ["- ", "* ", "• "] where line.hasPrefix(prefix) {
            flush()
            line = String(line.dropFirst(prefix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
            if line.hasPrefix("**") { line = line.replacingOccurrences(of: "**", with: "") }
            break
        }
        cur.append(line)
    }
    flush()

    func splitFirst(_ s: String) -> (String, String) {
        let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
        let scalars = Array(trimmed.unicodeScalars)
        var inBacktick = false
        for (i, r) in scalars.enumerated() {
            if r == "`" { inBacktick.toggle(); continue }
            if inBacktick { continue }
            switch r {
            case "。", "！", "？":
                return (
                    String(String.UnicodeScalarView(scalars[0...i])).trimmingCharacters(in: .whitespacesAndNewlines),
                    String(String.UnicodeScalarView(scalars[(i + 1)...])).trimmingCharacters(in: .whitespacesAndNewlines)
                )
            case ".", "!", "?":
                if i == scalars.count - 1 {
                    return (trimmed, "")
                }
                if Character(scalars[i + 1]).isWhitespace {
                    if r == "." && i > 0 && i <= 2 && (48...57).contains(scalars[i - 1].value) { continue }
                    return (
                        String(String.UnicodeScalarView(scalars[0...i])).trimmingCharacters(in: .whitespacesAndNewlines),
                        String(String.UnicodeScalarView(scalars[(i + 1)...])).trimmingCharacters(in: .whitespacesAndNewlines)
                    )
                }
            default:
                break
            }
        }
        return (trimmed, "")
    }

    for (i, para) in paras.enumerated() {
        let candidate = activityRegexReplace(activityReGreetingPrefix, para, with: "").trimmingCharacters(in: .whitespacesAndNewlines)
        if candidate.isEmpty { continue }
        if activityRegexMatches(activityReRoleBoilerplate, candidate) {
            let (_, rest) = splitFirst(candidate)
            let restT = rest.trimmingCharacters(in: .whitespacesAndNewlines)
            if !restT.isEmpty { return splitFirst(restT).0 }
            if i + 1 < paras.count { continue }
        }
        return splitFirst(candidate).0
    }
    return ""
}

private func activityExtractAssignmentSummary(
    descVal: String,
    titleVal: String,
    displayName: String,
    subTasks: [CollabSubTask],
    wlSummary: String?,
    brief: String,
    sections: [CollabBriefSection]
) -> String {
    if !descVal.isEmpty && !activityIsGenericCollabName(descVal) {
        return activityCleanSingleLine(descVal, maxRunes: 120)
    }
    if subTasks.count > 1 {
        let labels: [String] = subTasks.compactMap { st in
            if !st.name.isEmpty { return st.name }
            if !st.task.isEmpty { return activityFirstSubstantiveSentence(st.task) }
            return nil
        }.filter { !$0.isEmpty }
        if labels.count == 2 { return activityCleanSingleLine("\(labels[0]), \(labels[1])", maxRunes: 120) }
        if labels.count > 2 { return activityCleanSingleLine("\(labels[0]), \(labels[1]) +\(labels.count - 2)", maxRunes: 120) }
    }
    if let s = wlSummary?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty, !activityIsGenericCollabName(s) {
        return activityCleanSingleLine(s, maxRunes: 120)
    }
    if !titleVal.isEmpty && !activityIsGenericCollabName(titleVal) &&
        activityCleanDisplayName(titleVal).caseInsensitiveCompare(displayName) != .orderedSame {
        return activityCleanSingleLine(titleVal, maxRunes: 120)
    }
    for sec in sections where !sec.heading.isEmpty && activityRegexMatches(activityReTaskHeading, sec.heading.trimmingCharacters(in: .whitespacesAndNewlines)) {
        let s = activityFirstSubstantiveSentence(sec.body)
        if !s.isEmpty { return activityCleanSingleLine(s, maxRunes: 120) }
    }
    for sec in sections where sec.kind != "rules" {
        let s = activityFirstSubstantiveSentence(sec.body)
        if !s.isEmpty { return activityCleanSingleLine(s, maxRunes: 120) }
    }
    if !brief.isEmpty {
        let s = activityFirstSubstantiveSentence(brief)
        if !s.isEmpty { return activityCleanSingleLine(s, maxRunes: 120) }
    }
    return ""
}

private func activityFindBalancedJSONObjectEnd(_ bytes: [UInt8], start: Int) -> Int {
    var depth = 0
    var inStr = false
    var escaped = false
    var i = start
    while i < bytes.count {
        let c = bytes[i]
        if inStr {
            if escaped { escaped = false; i += 1; continue }
            if c == UInt8(ascii: "\\") { escaped = true; i += 1; continue }
            if c == UInt8(ascii: "\"") { inStr = false }
            i += 1
            continue
        }
        switch c {
        case UInt8(ascii: "\""): inStr = true
        case UInt8(ascii: "{"): depth += 1
        case UInt8(ascii: "}"):
            depth -= 1
            if depth == 0 { return i + 1 }
        default: break
        }
        i += 1
    }
    return -1
}

private func activityExtractCollabOutputState(
    rawOut: String,
    wl: WorkLogPayload?,
    updatedAtIso: String
) -> (conversationID: String, updates: [CollabUpdate], handoff: String, matchedCreated: Bool) {
    var work = rawOut.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
    var conversationID = ""
    var matchedCreated = false
    let marker = "created the following subagent:"
    if let range = work.range(of: marker, options: .caseInsensitive) {
        matchedCreated = true
        let afterMarker = range.upperBound
        let bytes = Array(work.utf8)
        if let brace = work[afterMarker...].firstIndex(of: "{") {
            let objStart = work.utf8.distance(from: work.startIndex, to: brace)
            let objEnd = activityFindBalancedJSONObjectEnd(bytes, start: objStart)
            if objEnd > objStart {
                let chunk = String(decoding: bytes[objStart..<objEnd], as: UTF8.self)
                if let data = chunk.data(using: .utf8),
                   let meta = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] {
                    let ci = activityCaseInsensitiveMap(meta)
                    conversationID = activityGetCollabString(meta, ci, ["conversationId", "conversation_id", "agent_id", "id"])
                }
                work = String(decoding: bytes[0..<objStart], as: UTF8.self) + String(decoding: bytes[objEnd...], as: UTF8.self)
            } else {
                let lineStart = work.utf8.distance(from: work.startIndex, to: range.lowerBound)
                if let nl = bytes[lineStart...].firstIndex(of: UInt8(ascii: "\n")) {
                    work = String(decoding: bytes[0..<lineStart], as: UTF8.self) + String(decoding: bytes[(nl + 1)...], as: UTF8.self)
                } else {
                    work = String(decoding: bytes[0..<lineStart], as: UTF8.self)
                }
            }
        } else {
            let lineStart = work.utf8.distance(from: work.startIndex, to: range.lowerBound)
            if let nl = bytes[lineStart...].firstIndex(of: UInt8(ascii: "\n")) {
                work = String(decoding: bytes[0..<lineStart], as: UTF8.self) + String(decoding: bytes[(nl + 1)...], as: UTF8.self)
            } else {
                work = String(decoding: bytes[0..<lineStart], as: UTF8.self)
            }
        }
    }

    if conversationID.isEmpty, let cid = activityRegexGroup(activityReConversationIDKV, rawOut, index: 1) {
        conversationID = cid.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var handoffLines: [String] = []
    var updates: [CollabUpdate] = []
    var seenUpdates = Set<String>()
    for rawLine in work.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
        let trimLine = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimLine.isEmpty {
            if !handoffLines.isEmpty { handoffLines.append("") }
            continue
        }
        if activityRegexMatches(activityReAsyncNoticeLine, trimLine) { continue }
        if activityRegexMatches(activityReProgressLine, trimLine) {
            if !seenUpdates.contains(trimLine) {
                seenUpdates.insert(trimLine)
                updates.append(CollabUpdate(text: trimLine, at: updatedAtIso))
            }
            continue
        }
        handoffLines.append(rawLine)
    }

    if let wl, activityIsStatusActive(wl.status) {
        let note = wl.summary.trimmingCharacters(in: .whitespacesAndNewlines)
        if !note.isEmpty && activityRegexMatches(activityReProgressLine, note) && !seenUpdates.contains(note) {
            seenUpdates.insert(note)
            updates.append(CollabUpdate(text: note, at: updatedAtIso))
        }
    }
    if updates.count > 3 { updates = Array(updates.suffix(3)) }

    var handoff = handoffLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
    if handoff.hasPrefix("{") && handoff.hasSuffix("}"),
       let data = handoff.data(using: .utf8),
       let env = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
       !env.isEmpty {
        let ci = activityCaseInsensitiveMap(env)
        if conversationID.isEmpty {
            conversationID = activityGetCollabString(env, ci, ["conversationId", "conversation_id"])
        }
        let unwrapped = activityGetCollabString(env, ci, ["result", "output", "handoff", "response", "summary", "text"])
        if !unwrapped.isEmpty {
            handoff = unwrapped.trimmingCharacters(in: .whitespacesAndNewlines)
        } else if env.keys.allSatisfy({ activityCollabMetaOnlyKeys.contains($0.lowercased()) }) {
            handoff = ""
        }
    }
    if !handoff.isEmpty {
        handoff = activityFormatOutputPreview(handoff, maxRunes: 4000)
    }
    return (conversationID, updates, handoff, matchedCreated)
}

private func activityResolveCollabPhase(
    kind: String,
    normalizedStatus: String,
    tcName: String,
    itemName: String,
    handoff: String,
    conversationID: String,
    matchedCreated: Bool
) -> String {
    switch normalizedStatus {
    case "pending": return ProtocolConstants.collabPhasePending
    case "failed": return ProtocolConstants.collabPhaseFailed
    case "running": return ProtocolConstants.collabPhaseWorking
    case "done":
        var base = activityNormalizeToolBaseName(tcName)
        if base.isEmpty { base = activityNormalizeToolBaseName(itemName) }
        if base.hasPrefix("run ") {
            base = String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if kind == ProtocolConstants.collabKindAssignment && handoff.isEmpty &&
            (base == "invoke_subagent" || matchedCreated || !conversationID.isEmpty) {
            return ProtocolConstants.collabPhaseDispatched
        }
        return ProtocolConstants.collabPhaseReported
    default:
        return ProtocolConstants.collabPhaseWorking
    }
}

private func activityBuildSubagentTelemetry(_ meta: SubagentRunMeta) -> SubagentTelemetry? {
    if meta.durationMs <= 0 && meta.activeStreamMs <= 0 && meta.ttftMs <= 0 && meta.tokensPerSec <= 0 && meta.usage == nil {
        return nil
    }
    var t = SubagentTelemetry(
        durationMs: max(0, meta.durationMs),
        activeStreamMs: max(0, meta.activeStreamMs),
        ttftMs: max(0, meta.ttftMs)
    )
    var genTok: Int64 = 0
    if let u = meta.usage {
        let inTok = max(0, u.inputTokens)
        let outTok = max(0, u.outputTokens)
        let reasonTok = max(0, u.reasoningTokens)
        let cacheRead = max(0, u.cachedTokens)
        let cacheWrite = max(0, u.cacheWriteTokens)
        let isCodex = meta.harness.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == ProtocolConstants.harnessCodex
        let effectiveIn = isCodex ? max(0, inTok - cacheRead) : inTok
        let effectiveReason: Int64 = isCodex ? 0 : reasonTok
        t.totalTokens = effectiveIn + cacheRead + cacheWrite + outTok + effectiveReason
        t.inputTokens = effectiveIn
        t.outputTokens = outTok
        t.reasoningTokens = effectiveReason
        t.cachedTokens = cacheRead
        t.cacheWriteTokens = cacheWrite
        if u.costUsd > 0 && u.costUsd.isFinite {
            t.costUsd = u.costUsd
        }
        t.costSource = u.costSource.trimmingCharacters(in: .whitespacesAndNewlines)
        genTok = outTok + effectiveReason
    }
    var tps = (meta.tokensPerSec.isFinite && meta.tokensPerSec > 0) ? (floor(meta.tokensPerSec * 10.0 + 0.5) / 10.0) : 0
    if tps <= 0 && genTok > 0 {
        let denomMs = t.activeStreamMs > 0 ? t.activeStreamMs : t.durationMs
        if denomMs > 0 {
            let raw = Double(genTok) / (Double(denomMs) / 1_000.0)
            if raw.isFinite && raw > 0 {
                tps = floor(raw * 10.0 + 0.5) / 10.0
            }
        }
    }
    t.tokensPerSec = tps
    if tps >= 70 {
        t.throughputTier = "fast"
    } else if tps >= 25 {
        t.throughputTier = "steady"
    } else if tps > 0 {
        t.throughputTier = "slow"
    }
    return t
}

private func activityMergeSubagentRunMeta(_ base: SubagentRunMeta?, _ incoming: SubagentRunMeta?) -> SubagentRunMeta? {
    guard var out = base else { return incoming }
    guard let inc = incoming else { return out }
    if !inc.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.childSessionId = inc.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    if !inc.role.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.role = inc.role.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    if !inc.harness.isEmpty { out.harness = inc.harness }
    if !inc.model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.model = inc.model.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    if !inc.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.reasoningEffort = inc.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    if inc.ephemeral { out.ephemeral = true }
    if !inc.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.prompt = inc.prompt }
    if !inc.finalReply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.finalReply = inc.finalReply }
    if inc.durationMs > 0 { out.durationMs = inc.durationMs }
    if inc.activeStreamMs > 0 { out.activeStreamMs = inc.activeStreamMs }
    if inc.ttftMs > 0 { out.ttftMs = inc.ttftMs }
    if inc.tokensPerSec > 0 { out.tokensPerSec = inc.tokensPerSec }
    if let u = inc.usage { out.usage = u }
    return out
}

private func activityMergeWorkLog(_ existing: WorkLogPayload, _ incoming: WorkLogPayload) -> WorkLogPayload {
    var out = existing
    if !incoming.entryId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.entryId = incoming.entryId }
    if !incoming.turnId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.turnId = incoming.turnId }
    if incoming.seq > 0 && (out.seq == 0 || incoming.seq < out.seq) { out.seq = incoming.seq }
    if !incoming.kind.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.kind = incoming.kind }
    let t = incoming.title.trimmingCharacters(in: .whitespacesAndNewlines)
    if !t.isEmpty && (out.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || activityIsGenericCollabName(out.title) || !activityIsGenericCollabName(t)) {
        out.title = incoming.title
    }
    if !incoming.summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.summary = incoming.summary
    } else if activityIsStatusActive(existing.status) && !incoming.status.isEmpty && !activityIsStatusActive(incoming.status) &&
        activityRegexMatches(activityReProgressLine, existing.summary.trimmingCharacters(in: .whitespacesAndNewlines)) {
        out.summary = ""
    }
    if !incoming.filePaths.isEmpty {
        let (_, paths) = activityMergeLocationsAndPaths([], out.filePaths + incoming.filePaths)
        out.filePaths = paths
    }
    out.additions = max(out.additions, incoming.additions)
    out.deletions = max(out.deletions, incoming.deletions)
    if !incoming.status.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.status = out.status.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? incoming.status
            : activityMergeStatus(out.status, incoming.status)
    }
    out.subagent = activityMergeSubagentRunMeta(out.subagent, incoming.subagent)
    return out
}

private func activityBuildSubagentCollab(
    tc: ToolCallState,
    wl: WorkLogPayload?,
    normalizedStatus: String,
    item: ActivityItem
) -> SubagentCollabItem? {
    let isFollowUp = activityIsFollowUpToolName(tc.name) || activityIsFollowUpToolName(item.name)
    let isAssignment = !isFollowUp && (
        item.category == ProtocolConstants.activityCategorySubagent ||
            activityClassifyCategory(kind: tc.kind, name: tc.name) == ProtocolConstants.activityCategorySubagent ||
            (wl != nil && (wl?.subagent != nil || activityClassifyCategory(kind: wl?.kind ?? "", name: wl?.title ?? "") == ProtocolConstants.activityCategorySubagent))
    )
    guard isFollowUp || isAssignment else { return nil }

    let (rawMap, ciMap) = activityParseCollabInputMap(tc.input, item.inputText)
    var out = SubagentCollabItem(
        kind: isFollowUp ? ProtocolConstants.collabKindFollowup : ProtocolConstants.collabKindAssignment
    )
    if let b = activityLookupCollabField(rawMap, ciMap, ["_truncated"]) as? Bool, b {
        out.briefTruncated = true
    }
    if let bytes = (activityLookupCollabField(rawMap, ciMap, ["_original_bytes"]) as? NSNumber)?.intValue, bytes > 0 {
        out.briefOriginalBytes = bytes
    }
    out.recipient = activityGetCollabString(rawMap, ciMap, ["Recipient", "recipient", "to", "agent_id", "target"])

    let updatedAtIso = activityNonZeroTimestampMs(item.updatedAt) != nil ? item.updatedAt : tc.updatedAt

    if isFollowUp {
        var brief = activityNormalizeBriefText(
            activityGetCollabString(rawMap, ciMap, ["Message", "message", "Prompt", "prompt", "text", "body", "content"])
        )
        if brief.isEmpty, let w = wl, !w.summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            brief = activityNormalizeBriefText(w.summary)
        }
        if brief.unicodeScalars.count > 6000 {
            if out.briefOriginalBytes == 0 { out.briefOriginalBytes = brief.utf8.count }
            out.briefTruncated = true
            brief = String(String.UnicodeScalarView(brief.unicodeScalars.prefix(6000)))
        }
        out.brief = brief
        for line in brief.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
            let clean = activityCleanSingleLine(line, maxRunes: 120)
            if !clean.isEmpty { out.summary = clean; break }
        }
        let rawOutput = tc.output.isEmpty ? item.output : tc.output
        let state = activityExtractCollabOutputState(rawOut: rawOutput, wl: wl, updatedAtIso: updatedAtIso)
        out.conversationId = state.conversationID
        out.updates = state.updates
        out.handoff = state.handoff
        out.phase = activityResolveCollabPhase(
            kind: out.kind,
            normalizedStatus: normalizedStatus,
            tcName: tc.name,
            itemName: item.name,
            handoff: out.handoff,
            conversationID: out.conversationId,
            matchedCreated: state.matchedCreated
        )
        return out
    }

    let subTasks = activityExtractSubTasks(rawMap, ciMap)
    out.subTasks = subTasks

    let subMeta = wl?.subagent
    if let sm = subMeta {
        out.childSessionId = sm.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        out.role = sm.role.trimmingCharacters(in: .whitespacesAndNewlines)
        out.harness = sm.harness.trimmingCharacters(in: .whitespacesAndNewlines)
        out.effort = sm.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines)
        out.ephemeral = sm.ephemeral
    }

    var rawType = activityGetCollabString(rawMap, ciMap, ["TypeName", "type_name", "agent_type", "subagent_type", "agent"])
    if rawType.isEmpty && subMeta != nil && !out.role.isEmpty { rawType = out.role }
    if rawType.isEmpty && !subTasks.isEmpty { rawType = activityInferSubTasksRawType(subTasks) }
    let typePair = activityMapCollabTypeCode(rawType)
    out.typeCode = typePair.code
    out.typeRaw = typePair.rawOut
    if out.typeCode.isEmpty && subMeta != nil { out.typeCode = "generalist" }

    var rawModel = activityGetCollabString(rawMap, ciMap, ["Model", "model"])
    if let sm = subMeta, !sm.model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        rawModel = sm.model.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    let modelPair = activityMapCollabModelCode(rawModel)
    out.modelCode = modelPair.code
    out.modelRaw = modelPair.rawOut
    if let sm = subMeta, !sm.model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        let m = sm.model.trimmingCharacters(in: .whitespacesAndNewlines)
        if out.modelRaw.isEmpty { out.modelRaw = m }
        out.modelDisplay = m
    }

    let rawWorkspace = activityGetCollabString(rawMap, ciMap, ["Workspace", "workspace", "isolation"])
    out.workspaceCode = activityMapCollabWorkspaceCode(rawWorkspace)

    let roleVal = activityGetCollabString(rawMap, ciMap, ["Role", "role"])
    let agentTypeVal = activityGetCollabString(rawMap, ciMap, ["agent_type", "subagent_type"])
    let nameVal = activityGetCollabString(rawMap, ciMap, ["name", "Name"])
    let titleVal = activityGetCollabString(rawMap, ciMap, ["Title", "title"])
    let descVal = activityGetCollabString(rawMap, ciMap, ["description", "Description"])

    if subMeta != nil, let w = wl, !w.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, w.title != item.id, !activityIsGenericCollabName(w.title) {
        out.displayName = activityCleanDisplayName(w.title)
        out.nameSource = "role"
    } else if subMeta != nil && !out.role.isEmpty && !activityIsGenericCollabName(out.role) {
        out.displayName = activityFormatRoleDisplayName(out.role)
        out.nameSource = "role"
    } else if !roleVal.isEmpty && !activityIsGenericCollabName(roleVal) {
        out.displayName = activityCleanDisplayName(roleVal)
        out.nameSource = "role"
    } else if !agentTypeVal.isEmpty && !activityIsGenericCollabName(agentTypeVal) {
        out.displayName = activityCleanDisplayName(agentTypeVal)
        out.nameSource = "agent_type"
    } else if !nameVal.isEmpty && !activityIsGenericCollabName(nameVal) {
        out.displayName = activityCleanDisplayName(nameVal)
        out.nameSource = "role"
    } else if subTasks.count == 1 && !subTasks[0].name.isEmpty && !activityIsGenericCollabName(subTasks[0].name) {
        out.displayName = activityCleanDisplayName(subTasks[0].name)
        out.nameSource = "role"
    } else if !titleVal.isEmpty && !activityIsGenericCollabName(titleVal) {
        out.displayName = activityCleanDisplayName(titleVal)
        out.nameSource = "role"
    } else if let w = wl, !w.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, w.title != item.id, !activityIsGenericCollabName(w.title) {
        out.displayName = activityCleanDisplayName(w.title)
        out.nameSource = "role"
    } else if rawMap.isEmpty && wl == nil && !item.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && item.title != item.id && !activityIsGenericCollabName(item.title) {
        out.displayName = activityCleanDisplayName(item.title)
        out.nameSource = "role"
    } else if !descVal.isEmpty && !activityIsGenericCollabName(descVal) {
        out.displayName = ""
        out.nameSource = "description"
    } else if !out.typeCode.isEmpty {
        out.displayName = ""
        out.nameSource = "type"
    } else {
        out.displayName = ""
        out.nameSource = "ordinal"
    }

    out.monogram = activityDeriveMonogram(displayName: out.displayName, nameSource: out.nameSource, typeCode: out.typeCode)

    var brief = activityGetCollabString(rawMap, ciMap, ["Prompt", "prompt", "Message", "message", "instructions", "task"])
    if let sm = subMeta, !sm.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        brief = sm.prompt
    }
    let ctxText = activityGetCollabString(rawMap, ciMap, ["context", "Context"])
    if brief.isEmpty && !subTasks.isEmpty {
        brief = activitySynthesizeSubTasksBrief(ctxText, subTasks)
    } else if brief.isEmpty && !ctxText.isEmpty {
        brief = ctxText
    } else if brief.isEmpty && !descVal.isEmpty {
        brief = descVal
    } else if brief.isEmpty, let w = wl, !w.summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        brief = w.summary
    }

    brief = activityNormalizeBriefText(brief)
    var sections = brief.isEmpty ? [] : activityParseBriefSections(brief)
    if brief.unicodeScalars.count > 6000 {
        if out.briefOriginalBytes == 0 { out.briefOriginalBytes = brief.utf8.count }
        out.briefTruncated = true
        brief = String(String.UnicodeScalarView(brief.unicodeScalars.prefix(6000)))
        var remaining = 6000
        sections = sections.compactMap { sec in
            guard remaining > 0 else { return nil }
            let scalars = Array(sec.body.unicodeScalars)
            if scalars.count <= remaining {
                remaining -= scalars.count
                return sec
            }
            let clipped = String(String.UnicodeScalarView(scalars.prefix(remaining)))
            remaining = 0
            return CollabBriefSection(kind: sec.kind, heading: sec.heading, body: clipped)
        }
    }
    out.brief = brief
    out.briefSections = sections

    var summaryWL = wl
    if subMeta != nil, let w = wl, !activityIsStatusActive(normalizedStatus),
       activityRegexMatches(activityReProgressLine, w.summary.trimmingCharacters(in: .whitespacesAndNewlines)),
       !out.brief.isEmpty {
        var cp = w
        cp.summary = ""
        summaryWL = cp
    }
    out.summary = activityExtractAssignmentSummary(
        descVal: descVal,
        titleVal: titleVal,
        displayName: out.displayName,
        subTasks: subTasks,
        wlSummary: summaryWL?.summary,
        brief: out.brief,
        sections: sections
    )

    let rawOutput = tc.output.isEmpty ? item.output : tc.output
    var state = activityExtractCollabOutputState(rawOut: rawOutput, wl: wl, updatedAtIso: updatedAtIso)
    if let sm = subMeta, !sm.finalReply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        state.handoff = activityFormatOutputPreview(activityNormalizeBriefText(sm.finalReply), maxRunes: 4000)
    }
    out.conversationId = state.conversationID
    out.updates = state.updates
    out.handoff = state.handoff
    out.phase = activityResolveCollabPhase(
        kind: out.kind,
        normalizedStatus: normalizedStatus,
        tcName: tc.name,
        itemName: item.name,
        handoff: out.handoff,
        conversationID: out.conversationId,
        matchedCreated: state.matchedCreated
    )
    if let sm = subMeta {
        out.metrics = activityBuildSubagentTelemetry(sm)
    }
    return out
}

private func activityFinalizeCollabPostPass(
    items: inout [ActivityItem],
    rawTCByIdx: [Int: ToolCallState],
    rawWLsByIdx: [Int: [WorkLogPayload]]
) {
    guard !items.isEmpty else { return }

    // Pass 1: build rich SubagentCollabItem from merged ToolCall + WorkLogs.
    for i in items.indices {
        let tc = rawTCByIdx[i] ?? ToolCallState()
        let wls = rawWLsByIdx[i] ?? []
        let effectiveWL: WorkLogPayload?
        if wls.count == 1 {
            effectiveWL = wls[0]
        } else if wls.count > 1 {
            var merged = wls[0]
            for next in wls.dropFirst() {
                merged = activityMergeWorkLog(merged, next)
            }
            effectiveWL = merged
        } else {
            effectiveWL = nil
        }

        if items[i].category != ProtocolConstants.activityCategorySubagent &&
            !activityIsFollowUpToolName(items[i].name) &&
            !activityIsFollowUpToolName(tc.name) &&
            (effectiveWL == nil || effectiveWL?.subagent == nil) {
            continue
        }

        guard var collab = activityBuildSubagentCollab(tc: tc, wl: effectiveWL, normalizedStatus: items[i].status, item: items[i]) else {
            continue
        }
        if let sm = effectiveWL?.subagent, sm.durationMs > 0 {
            items[i].durationMs = sm.durationMs
        }

        if wls.count > 1 {
            var extra: [CollabUpdate] = []
            var seen = Set<String>()
            for wl in wls.dropLast() {
                let note = wl.summary.trimmingCharacters(in: .whitespacesAndNewlines)
                if note.isEmpty || note == collab.summary || note == collab.brief || seen.contains(note) { continue }
                if activityIsStatusActive(wl.status) || activityRegexMatches(activityReProgressLine, note) {
                    seen.insert(note)
                    extra.append(CollabUpdate(text: note))
                }
            }
            for u in collab.updates where !u.text.isEmpty && !seen.contains(u.text) {
                seen.insert(u.text)
                extra.append(u)
            }
            if extra.count > 3 { extra = Array(extra.suffix(3)) }
            collab.updates = extra
        }

        items[i].collab = collab
    }

    // Pass 2: assign deterministic per-turn ordinals, toneIndex, monogram fallback, and clean titles.
    var turnOrdinals: [String: Int] = [:]
    for i in items.indices {
        guard items[i].category == ProtocolConstants.activityCategorySubagent,
              let c = items[i].collab,
              c.kind == ProtocolConstants.collabKindAssignment else { continue }
        let turnKey = items[i].turnId.trimmingCharacters(in: .whitespacesAndNewlines)
        let ord = (turnOrdinals[turnKey] ?? 0) + 1
        turnOrdinals[turnKey] = ord
        items[i].collab?.ordinal = ord
        items[i].collab?.toneIndex = (ord - 1) % 4
        if c.monogram.isEmpty {
            items[i].collab?.monogram = "#\(ord)"
        }
        if !c.displayName.isEmpty && c.nameSource != "description" {
            items[i].title = c.displayName
        } else if !c.summary.isEmpty {
            items[i].title = c.summary
        } else if activityIsGenericCollabName(items[i].title) {
            items[i].title = "#\(ord)"
        }
    }

    // Pass 3: link send_message follow-ups onto target colleague assignments.
    func matchByID(_ cand: ActivityItem, _ recipient: String) -> Bool {
        guard cand.category == ProtocolConstants.activityCategorySubagent,
              let c = cand.collab,
              c.kind == ProtocolConstants.collabKindAssignment else { return false }
        let cid = c.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cid.isEmpty && cid.caseInsensitiveCompare(recipient) == .orderedSame { return true }
        let child = c.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        return !child.isEmpty && child.caseInsensitiveCompare(recipient) == .orderedSame
    }
    func matchByNameOrRole(_ cand: ActivityItem, _ recipient: String) -> Bool {
        guard cand.category == ProtocolConstants.activityCategorySubagent,
              let c = cand.collab,
              c.kind == ProtocolConstants.collabKindAssignment else { return false }
        let dn = c.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        if !dn.isEmpty && dn.caseInsensitiveCompare(recipient) == .orderedSame { return true }
        let role = c.role.trimmingCharacters(in: .whitespacesAndNewlines)
        return !role.isEmpty && role.caseInsensitiveCompare(recipient) == .orderedSame
    }

    for i in items.indices {
        guard let c = items[i].collab, c.kind == ProtocolConstants.collabKindFollowup else { continue }
        let recipient = c.recipient.trimmingCharacters(in: .whitespacesAndNewlines)
        var targetIdx = -1
        if !recipient.isEmpty {
            let turnID = items[i].turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            let preds = Array((0..<i).reversed())
            let succs = Array((i + 1)..<items.count)
            for j in preds where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByID(items[j], recipient) {
                targetIdx = j; break
            }
            if targetIdx < 0 {
                for j in succs where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByID(items[j], recipient) {
                    targetIdx = j; break
                }
            }
            if targetIdx < 0 {
                for j in preds where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByNameOrRole(items[j], recipient) {
                    targetIdx = j; break
                }
            }
            if targetIdx < 0 {
                for j in succs where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByNameOrRole(items[j], recipient) {
                    targetIdx = j; break
                }
            }
            let fuSeq = items[i].seq
            func isPriorOrUnsequenced(_ j: Int) -> Bool {
                fuSeq == 0 || items[j].seq == 0 || items[j].seq <= fuSeq
            }
            if targetIdx < 0 {
                for j in preds where matchByID(items[j], recipient) { targetIdx = j; break }
            }
            if targetIdx < 0 {
                for j in succs.reversed() where isPriorOrUnsequenced(j) && matchByID(items[j], recipient) { targetIdx = j; break }
            }
            if targetIdx < 0 {
                for j in preds where matchByNameOrRole(items[j], recipient) { targetIdx = j; break }
            }
            if targetIdx < 0 {
                for j in succs.reversed() where isPriorOrUnsequenced(j) && matchByNameOrRole(items[j], recipient) { targetIdx = j; break }
            }
        }

        let fuItemId = items[i].id
        let fuStartedAt = items[i].startedAt
        let fuTitleGeneric = activityIsGenericCollabName(items[i].title)
        if targetIdx >= 0 {
            let targetItemId = items[targetIdx].id
            items[i].collab?.linkedItemId = targetItemId
            let text = c.brief.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                ? c.summary.trimmingCharacters(in: .whitespacesAndNewlines)
                : c.brief.trimmingCharacters(in: .whitespacesAndNewlines)
            if !text.isEmpty {
                items[targetIdx].collab?.followUps.append(CollabFollowUp(itemId: fuItemId, text: text, at: fuStartedAt))
            }
            if !c.summary.isEmpty && fuTitleGeneric { items[i].title = c.summary }
        } else {
            items[i].category = ProtocolConstants.activityCategoryTool
            items[i].collab?.linkedItemId = ""
            if !c.summary.isEmpty && fuTitleGeneric { items[i].title = c.summary }
        }
    }
}

// MARK: - ActivitySummaryCard

@MainActor
public struct ActivitySummaryCard: View {
    public let summary: ActivitySummary
    public let turnActive: Bool
    public let hostId: String
    public let projectId: String
    public let worktreeId: String
    public let onOpenChildSession: ((String) -> Void)?

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded = false
    @State private var expandedItemIds: Set<String> = []

    public init(
        summary: ActivitySummary,
        turnActive: Bool = false,
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
        onOpenChildSession: ((String) -> Void)? = nil
    ) {
        self.summary = summary
        self.turnActive = turnActive
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.onOpenChildSession = onOpenChildSession
    }

    private var summaryText: String {
        formatActivitySummaryText(summary, localeTag: locale)
    }

    private var inlineActivePreview: String {
        guard let item = summary.items.last(where: { it in
            guard it.active && it.category != ProtocolConstants.activityCategorySubagent else { return false }
            if let c = it.collab, c.kind == ProtocolConstants.collabKindFollowup && !c.linkedItemId.isEmpty {
                return false
            }
            return true
        }) else { return "" }
        let raw = item.command.isEmpty ? (item.title.isEmpty ? item.name : item.title) : item.command
        return summarizePeerBody(raw, maxChars: 42)
    }

    public var body: some View {
        if summary.hasActivity && !summaryText.isEmpty {
            let subagents = summary.subagentItems()
            let drawerItems = summary.items.filter { item in
                !(item.collab?.kind == ProtocolConstants.collabKindFollowup && !(item.collab?.linkedItemId ?? "").isEmpty)
            }

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                Button {
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        expanded.toggle()
                    }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        if summary.activeCount > 0 && !reduceMotion {
                            ProgressView()
                                .scaleEffect(0.62)
                                .tint(palette.accent)
                                .frame(width: 14, height: 14)
                        } else {
                            Image(systemName: summary.failedCount > 0 ? "exclamationmark.triangle.fill" : "wrench.and.screwdriver")
                                .font(.system(size: 12, weight: .medium))
                                .foregroundStyle(summary.failedCount > 0 ? palette.badgeWarning : palette.textMuted)
                        }

                        Text(summaryText)
                            .font(.skein(size: 12.5, weight: .medium))
                            .foregroundStyle(summary.activeCount > 0 ? palette.text : palette.textMuted)
                            .lineLimit(1)

                        if !expanded && !inlineActivePreview.isEmpty {
                            Text("· \(inlineActivePreview)")
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }

                        if !expanded && summary.failedCount > 0 {
                            Text(skeinTr(locale, SkeinStr.timeline_activity_failed_badge, summary.failedCount))
                                .font(.skein(size: 10, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1.5)
                                .background(palette.badgeDeletion.opacity(0.14))
                                .clipShape(Capsule())
                        }

                        Image(systemName: "chevron.right")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .rotationEffect(.degrees(expanded ? 90 : 0))

                        Spacer(minLength: 0)
                    }
                    .padding(.vertical, 4)
                    .padding(.horizontal, 4)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                // Preserved side-by-side colleague cards stay visible even when folded.
                if !subagents.isEmpty {
                    SubagentCollabCardsView(
                        items: subagents,
                        turnActive: turnActive,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId,
                        onOpenChildSession: onOpenChildSession
                    )
                }

                if expanded {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(drawerItems) { item in
                            ActivityDetailRow(
                                item: item,
                                expanded: expandedItemIds.contains(item.id),
                                onToggle: {
                                    if expandedItemIds.contains(item.id) {
                                        expandedItemIds.remove(item.id)
                                    } else {
                                        expandedItemIds.insert(item.id)
                                    }
                                }
                            )
                        }
                    }
                    .padding(.leading, SkeinWidgetTokens.space2)
                    .overlay(alignment: .leading) {
                        RoundedRectangle(cornerRadius: 1)
                            .fill(palette.borderSubtle)
                            .frame(width: 2)
                            .padding(.vertical, 2)
                    }
                }
            }
        }
    }
}

@MainActor
private struct ActivityDetailRow: View {
    let item: ActivityItem
    let expanded: Bool
    let onToggle: () -> Void

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private var accessColor: Color {
        switch item.accessKind.lowercased() {
        case ProtocolConstants.activityAccessWrite: return palette.badgeAddition
        case ProtocolConstants.activityAccessExecute: return palette.badgeWarning
        case ProtocolConstants.activityAccessSubagent: return palette.colleague2
        default: return palette.statusInfo
        }
    }

    private var accessLabelKey: String {
        switch item.accessKind.lowercased() {
        case ProtocolConstants.activityAccessWrite: return SkeinStr.tool_access_write
        case ProtocolConstants.activityAccessExecute: return SkeinStr.tool_access_execute
        case ProtocolConstants.activityAccessSubagent: return SkeinStr.tool_access_subagent
        default: return SkeinStr.tool_access_read
        }
    }

    private var approvalBadge: (key: String, color: Color)? {
        switch item.approvalDecision.lowercased() {
        case ProtocolConstants.approvalDecisionAllowedOnce:
            return (SkeinStr.approval_decision_allowed_once, palette.badgeSuccess)
        case ProtocolConstants.approvalDecisionAllowedSession:
            return (SkeinStr.approval_decision_allowed_session, palette.statusInfo)
        case ProtocolConstants.approvalDecisionDenied:
            return (SkeinStr.approval_decision_denied, palette.badgeDeletion)
        default:
            return nil
        }
    }

    private var isFailed: Bool {
        let s = item.status.lowercased()
        return s == "failed" || s == "error" || s == "cancelled" || s == "canceled"
    }

    private var copyPayload: String {
        var sections: [String] = []
        if !item.command.isEmpty {
            sections.append("\(skeinTr(locale, SkeinStr.timeline_activity_detail_command)):\n\(item.command)")
        }
        if !item.summary.isEmpty && item.summary != item.command {
            sections.append("\(skeinTr(locale, SkeinStr.timeline_activity_detail_summary)):\n\(item.summary)")
        }
        if !item.filePaths.isEmpty {
            sections.append("\(skeinTr(locale, SkeinStr.timeline_activity_detail_files)):\n\(item.filePaths.joined(separator: "\n"))")
        }
        if !item.inputText.isEmpty {
            sections.append("\(skeinTr(locale, SkeinStr.timeline_activity_detail_input)):\n\(item.inputText)")
        }
        if !item.output.isEmpty {
            sections.append("\(skeinTr(locale, SkeinStr.timeline_activity_detail_output)):\n\(item.output)")
        }
        return sections.isEmpty ? (item.title.isEmpty ? item.name : item.title) : sections.joined(separator: "\n\n")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Button(action: onToggle) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Circle()
                        .fill(isFailed ? palette.badgeDeletion : accessColor)
                        .frame(width: 6, height: 6)

                    Text(item.command.isEmpty ? (item.title.isEmpty ? item.name : item.title) : item.command)
                        .font(.skeinMono(size: 11.5, weight: .medium))
                        .foregroundStyle(isFailed ? palette.badgeDeletion : palette.text)
                        .lineLimit(1)

                    if let badge = approvalBadge {
                        Text(skeinTr(locale, badge.key))
                            .font(.skein(size: 9.5, weight: .semibold))
                            .foregroundStyle(badge.color)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1.5)
                            .background(badge.color.opacity(0.14))
                            .clipShape(Capsule())
                    }

                    Spacer(minLength: 4)

                    if item.additions > 0 || item.deletions > 0 {
                        Text("+\(item.additions) -\(item.deletions)")
                            .font(.skeinMono(size: 10.5))
                            .monospacedDigit()
                            .foregroundStyle(palette.textMuted)
                    }

                    if item.durationMs >= 1_000 {
                        Text(formatActivityDuration(item.durationMs))
                            .font(.skeinMono(size: 10.5))
                            .monospacedDigit()
                            .foregroundStyle(palette.textMuted)
                    } else if item.active {
                        ProgressView()
                            .scaleEffect(0.55)
                            .tint(palette.accent)
                    }

                    Image(systemName: "chevron.down")
                        .font(.system(size: 9, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .rotationEffect(.degrees(expanded ? 180 : 0))
                }
                .frame(maxWidth: .infinity, minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if expanded {
                VStack(alignment: .leading, spacing: 6) {
                    HStack {
                        Text(skeinTr(locale, accessLabelKey))
                            .font(.skein(size: 10.5, weight: .semibold))
                            .foregroundStyle(accessColor)
                        if isFailed {
                            Text(skeinTr(locale, SkeinStr.timeline_tool_failed))
                                .font(.skein(size: 10.5, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                        }
                        Spacer()
                        Button {
                            UIPasteboard.general.string = copyPayload
                            store.showToast(title: .key(SkeinStr.timeline_activity_copied_detail), tone: .success)
                        } label: {
                            HStack(spacing: 3) {
                                Image(systemName: "doc.on.doc")
                                    .font(.system(size: 10))
                                Text(skeinTr(locale, SkeinStr.timeline_activity_copy_detail))
                                    .font(.skein(size: 10.5, weight: .medium))
                            }
                            .foregroundStyle(palette.accent)
                            .padding(.horizontal, 6)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }

                    if !item.filePaths.isEmpty {
                        Text(item.filePaths.joined(separator: "\n"))
                            .font(.skeinMono(size: 10.5))
                            .foregroundStyle(palette.textMuted)
                            .textSelection(.enabled)
                    }

                    if !item.output.isEmpty {
                        let truncated = item.output.count > 2_400
                        let shown = truncated ? String(item.output.prefix(2_400)) + "…" : item.output
                        Text(shown)
                            .font(.skeinMono(size: 11))
                            .foregroundStyle(palette.text)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(SkeinWidgetTokens.space2)
                            .background(palette.background)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        if truncated {
                            Text(skeinTr(locale, SkeinStr.timeline_activity_output_truncated, 2_400))
                                .font(.skein(size: 10))
                                .foregroundStyle(palette.textMuted)
                        }
                    }
                }
                .padding(SkeinWidgetTokens.space2)
                .background(palette.surfaceInset)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space2)
        .padding(.vertical, 2)
        .background(palette.surface.opacity(0.6))
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
    }
}

// MARK: - ThoughtBlockView (Collapsible Thinking Disclosure)

@MainActor
public struct ThoughtBlockView: View {
    public let thoughts: [ThoughtBlock]

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded = false

    public init(thoughts: [ThoughtBlock]) {
        self.thoughts = thoughts
    }

    private var isStreaming: Bool {
        thoughts.contains(where: { !$0.completed })
    }

    private var totalDurationMs: Int64 {
        thoughts.reduce(0) { $0 + max(0, $1.durationMs) }
    }

    private var combinedText: String {
        thoughts.map(\.content)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
            .joined(separator: "\n\n")
    }

    public var body: some View {
        if !combinedText.isEmpty || isStreaming {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                Button {
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        expanded.toggle()
                    }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        if isStreaming && !reduceMotion {
                            ProgressView()
                                .scaleEffect(0.6)
                                .tint(palette.textMuted)
                                .frame(width: 12, height: 12)
                        } else {
                            Image(systemName: "sparkles")
                                .font(.system(size: 11, weight: .medium))
                                .foregroundStyle(palette.textMuted)
                        }
                        Text(skeinTr(locale, isStreaming ? SkeinStr.timeline_thought_running : SkeinStr.timeline_thought_bare))
                            .font(.skein(size: 12, weight: .medium))
                            .foregroundStyle(palette.textMuted)
                        if totalDurationMs > 0 {
                            Text("· \(formatActivityDuration(totalDurationMs))")
                                .font(.skeinMono(size: 11))
                                .monospacedDigit()
                                .foregroundStyle(palette.textMuted)
                        }
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9.5, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .rotationEffect(.degrees(expanded ? 90 : 0))
                        Spacer(minLength: 0)
                    }
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if expanded && !combinedText.isEmpty {
                    Text(combinedText)
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.textMuted)
                        .lineSpacing(3)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(SkeinWidgetTokens.spaceSnug)
                        .background(palette.surfaceInset)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(alignment: .leading) {
                            RoundedRectangle(cornerRadius: 2)
                                .fill(palette.borderControl.opacity(0.6))
                                .frame(width: 2.5)
                                .padding(.vertical, 6)
                                .padding(.leading, 1)
                        }
                }
            }
        }
    }
}
