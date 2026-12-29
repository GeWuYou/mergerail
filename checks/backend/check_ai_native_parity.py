#!/usr/bin/env python3
"""Enforce AI-Native Parity between OpenAPI operations, mergerail CLI commands/flags, and MCP tools/schemas.

Zero third-party dependencies (100% Python stdlib). Verifies that:
1. Every operationId in openapi/openapi.yaml is explicitly mapped in
   checks/backend/ai-native-parity.json under either `operations` or `exemptions`
   (never both, zero missing, zero stale entries).
2. Every exemption uses an allowed category and a non-empty concrete reason.
3. Every mapped MCP tool exists in backend/internal/mcpserver/*.go (non-test), has no
   colliding preview flag (`policy_dry_run`), and its inputSchema properties match the
   OpenAPI path/query parameters and non-readOnly requestBody fields (with explicit
   manifest overrides validated against OpenAPI to prevent rot).
4. Every mapped CLI root command, subcommand path, inline flag, and flag surface matches
   actual dispatchCommand() and flag.NewFlagSet() declarations in backend/cmd/mergerail/*.go
   (non-test) and covers OpenAPI query/requestBody fields (with explicit manifest aliases,
   positionals, and omissions validated against OpenAPI).
"""

from __future__ import annotations

import argparse
import dataclasses
import json
import pathlib
import re
import sys

ALLOWED_EXEMPTION_CATEGORIES = frozenset(
    {
        "probe_only",
        "browser_session_lifecycle",
        "webauthn_browser_ceremony",
        "cli_oauth_bootstrap",
    }
)

ALLOWED_MCP_EXTENSION_FIELDS = frozenset({"preview_only"})
FORBIDDEN_MCP_COLLIDING_FIELDS = frozenset({"policy_dry_run"})
GLOBAL_CLI_FLAGS = frozenset({"json"})
HTTP_METHODS = frozenset({"get", "post", "put", "patch", "delete"})

OPENAPI_PATH_PARAM_RE = re.compile(r"\{([A-Za-z0-9_.-]+)\}")
COMPONENT_PARAM_REF_RE = re.compile(r"#/components/parameters/([A-Za-z0-9_]+)")
COMPONENT_SCHEMA_REF_RE = re.compile(r"#/components/schemas/([A-Za-z0-9_]+)")
GO_FUNC_RE = re.compile(
    r"^func\s+(?:\([^)]*\)\s+)?([A-Za-z0-9_]+)(?:\[[^\]]*\])?\s*\(([^)]*)\)[^{]*\{",
    re.MULTILINE,
)
MCP_TOOL_NAME_RE = re.compile(r'\bName:\s*"(mq_[a-z0-9_]+)"')
CASE_LINE_RE = re.compile(r"^\s*case\s+(.+):")
QUOTED_STRING_RE = re.compile(r'"([^"]+)"')
FLAGSET_RE = re.compile(r"(\w+)\s*:=\s*flag\.NewFlagSet\(([^,]+),")


@dataclasses.dataclass(frozen=True)
class Violation:
    code: str
    target: str
    message: str


@dataclasses.dataclass
class OpenAPIOperation:
    operation_id: str
    path: str
    method: str
    path_params: set[str]
    query_params: set[str]
    body_schema: str | None
    body_fields: set[str]

    @property
    def expected_mcp_fields(self) -> set[str]:
        fields = set(self.query_params) | set(self.body_fields)
        pparams = set(self.path_params)
        if "owner" in pparams and "repo" in pparams:
            fields.add("repo")
            pparams -= {"owner", "repo"}
        fields |= pparams
        return fields

    @property
    def expected_cli_fields(self) -> set[str]:
        return set(self.query_params) | set(self.body_fields)


def repo_root_default() -> pathlib.Path:
    return pathlib.Path(__file__).resolve().parents[2]


def _parse_openapi_components(
    lines: list[str],
) -> tuple[dict[str, dict[str, str]], dict[str, dict[str, dict[str, object]]]]:
    comp_params: dict[str, dict[str, str]] = {}
    comp_schemas: dict[str, dict[str, dict[str, object]]] = {}
    in_comp = False
    section: str | None = None
    cur_name: str | None = None
    in_props = False
    last_prop: str | None = None

    for raw in lines:
        if not raw.strip() or raw.lstrip().startswith("#"):
            continue
        indent = len(raw) - len(raw.lstrip(" "))
        line = raw.strip()
        if indent == 0:
            in_comp = line == "components:"
            section = None
            cur_name = None
            continue
        if not in_comp:
            continue
        if indent == 2:
            section = line[:-1] if line.endswith(":") else None
            cur_name = None
            in_props = False
            continue
        if section == "parameters":
            if indent == 4 and line.endswith(":"):
                cur_name = line[:-1]
                comp_params[cur_name] = {}
            elif cur_name and indent == 6:
                if line.startswith("name:"):
                    comp_params[cur_name]["name"] = line.split(":", 1)[1].strip()
                elif line.startswith("in:"):
                    comp_params[cur_name]["in"] = line.split(":", 1)[1].strip()
        elif section == "schemas":
            if indent == 4 and line.endswith(":"):
                cur_name = line[:-1]
                comp_schemas[cur_name] = {}
                in_props = False
                last_prop = None
            elif cur_name:
                if indent == 6:
                    in_props = line == "properties:"
                    last_prop = None
                elif in_props and indent == 8 and line.endswith(":"):
                    last_prop = line[:-1]
                    comp_schemas[cur_name][last_prop] = {"ref": None, "readOnly": False}
                elif in_props and indent == 10 and last_prop is not None:
                    if line.startswith("$ref:"):
                        m = COMPONENT_SCHEMA_REF_RE.search(line)
                        if m:
                            comp_schemas[cur_name][last_prop]["ref"] = m.group(1)
                    elif line == "readOnly: true":
                        comp_schemas[cur_name][last_prop]["readOnly"] = True

    return comp_params, comp_schemas


def _expand_body_schema_fields(
    schema_name: str | None,
    comp_schemas: dict[str, dict[str, dict[str, object]]],
) -> set[str]:
    if not schema_name or schema_name not in comp_schemas:
        return set()
    fields: set[str] = set()
    for prop_name, prop_meta in comp_schemas[schema_name].items():
        if prop_meta.get("readOnly"):
            continue
        ref = prop_meta.get("ref")
        if (
            schema_name == "SystemSettingsUpdateRequest"
            and prop_name == "settings"
            and isinstance(ref, str)
            and ref in comp_schemas
        ):
            for sub_name, sub_meta in comp_schemas[ref].items():
                if not sub_meta.get("readOnly"):
                    fields.add(sub_name)
        else:
            fields.add(prop_name)
    return fields


def extract_openapi_operations(openapi_path: pathlib.Path) -> dict[str, OpenAPIOperation]:
    """Extract OpenAPI operations with path/query parameters and non-readOnly requestBody fields."""
    lines = openapi_path.read_text(encoding="utf-8").splitlines()
    comp_params, comp_schemas = _parse_openapi_components(lines)

    ops: dict[str, OpenAPIOperation] = {}
    in_paths = False
    cur_path: str | None = None
    path_params: list[dict[str, str]] = []
    cur_op: dict[str, object] | None = None
    section: str | None = None

    def _consume_param_line(target_list: list[dict[str, str]], line: str) -> None:
        ref_m = COMPONENT_PARAM_REF_RE.search(line)
        if ref_m and ref_m.group(1) in comp_params:
            target_list.append(dict(comp_params[ref_m.group(1)]))
            return
        dash_m = re.match(r"-\s*name:\s*([A-Za-z0-9_.-]+)", line)
        if dash_m:
            target_list.append({"name": dash_m.group(1)})
            return
        if line.startswith("name:"):
            target_list.append({"name": line.split(":", 1)[1].strip()})
        elif line.startswith("in:") and target_list:
            target_list[-1]["in"] = line.split(":", 1)[1].strip()

    def _finalize_op(raw_op: dict[str, object] | None) -> None:
        if not raw_op or not raw_op.get("id"):
            return
        op_id = str(raw_op["id"])
        op_path = str(raw_op["path"])
        p_params = set(OPENAPI_PATH_PARAM_RE.findall(op_path))
        q_params: set[str] = set()
        for param in raw_op["params"]:  # type: ignore[union-attr]
            pname = param.get("name", "")
            pin = param.get("in", "")
            if not pname:
                continue
            if pin == "path":
                p_params.add(pname)
            elif pin == "query":
                q_params.add(pname)
        body_schema = raw_op.get("body_ref")
        body_schema_str = str(body_schema) if isinstance(body_schema, str) else None
        body_fields = _expand_body_schema_fields(body_schema_str, comp_schemas)
        inline_fields: set[str] = raw_op["inline_body_fields"]  # type: ignore[assignment]
        body_fields |= inline_fields
        ops[op_id] = OpenAPIOperation(
            operation_id=op_id,
            path=op_path,
            method=str(raw_op["method"]),
            path_params=p_params,
            query_params=q_params,
            body_schema=body_schema_str,
            body_fields=body_fields,
        )

    inline_props_indent: int | None = None

    for raw in lines:
        if not raw.strip() or raw.lstrip().startswith("#"):
            continue
        indent = len(raw) - len(raw.lstrip(" "))
        line = raw.strip()
        if indent == 0:
            _finalize_op(cur_op)
            cur_op = None
            in_paths = line == "paths:"
            cur_path = None
            section = None
            continue
        if not in_paths:
            continue
        if indent == 2 and line.startswith("/") and line.endswith(":"):
            _finalize_op(cur_op)
            cur_op = None
            cur_path = line[:-1]
            path_params = []
            section = None
        elif indent == 4 and line == "parameters:":
            _finalize_op(cur_op)
            cur_op = None
            section = "path_params"
        elif indent == 4 and line.rstrip(":") in HTTP_METHODS and cur_path is not None:
            _finalize_op(cur_op)
            cur_op = {
                "id": None,
                "path": cur_path,
                "method": line.rstrip(":"),
                "params": [dict(p) for p in path_params],
                "body_ref": None,
                "inline_body_fields": set(),
            }
            section = None
            inline_props_indent = None
        elif section == "path_params" and indent >= 6:
            _consume_param_line(path_params, line)
        elif cur_op is not None:
            if indent == 6:
                inline_props_indent = None
                if line.startswith("operationId:"):
                    cur_op["id"] = line.split(":", 1)[1].strip().split("#", 1)[0].strip()
                    section = None
                elif line == "parameters:":
                    section = "op_params"
                elif line == "requestBody:":
                    section = "reqbody"
                else:
                    section = None
            elif section == "op_params":
                _consume_param_line(cur_op["params"], line)  # type: ignore[arg-type]
            elif section == "reqbody":
                ref_m = COMPONENT_SCHEMA_REF_RE.search(line)
                if ref_m and cur_op["body_ref"] is None:
                    cur_op["body_ref"] = ref_m.group(1)
                elif line == "properties:":
                    inline_props_indent = indent + 2
                elif inline_props_indent is not None:
                    if indent < inline_props_indent:
                        inline_props_indent = None
                    elif indent == inline_props_indent and line.endswith(":"):
                        cur_op["inline_body_fields"].add(line[:-1])  # type: ignore[union-attr]

    _finalize_op(cur_op)
    return ops


def extract_openapi_operation_ids(openapi_path: pathlib.Path) -> set[str]:
    """Extract all operationId values from the OpenAPI YAML paths section."""
    return set(extract_openapi_operations(openapi_path).keys())


def _extract_go_functions(go_dir: pathlib.Path) -> list[tuple[str, str, list[str], str]]:
    """Parse top-level non-test Go function definitions into (file, name, param_names, body)."""
    funcs: list[tuple[str, str, list[str], str]] = []
    for go_file in sorted(go_dir.glob("*.go")):
        if go_file.name.endswith("_test.go"):
            continue
        text = go_file.read_text(encoding="utf-8")
        for match in GO_FUNC_RE.finditer(text):
            fname = match.group(1)
            params: list[str] = []
            for part in match.group(2).split(","):
                tokens = part.strip().split()
                if tokens:
                    params.append(tokens[0])
            start = match.end()
            depth = 1
            i = start
            in_str: str | None = None
            n = len(text)
            while i < n and depth > 0:
                ch = text[i]
                if in_str is not None:
                    if ch == "\\" and in_str != "`":
                        i += 2
                        continue
                    if ch == in_str:
                        in_str = None
                else:
                    if ch == "/" and i + 1 < n and text[i + 1] == "/":
                        nl = text.find("\n", i)
                        i = n if nl == -1 else nl
                        continue
                    if ch in ('"', "`"):
                        in_str = ch
                    elif ch == "{":
                        depth += 1
                    elif ch == "}":
                        depth -= 1
                i += 1
            funcs.append((go_file.name, fname, params, text[start : max(start, i - 1)]))
    return funcs


def _extract_top_level_map_keys(block: str, open_brace_idx: int) -> set[str]:
    keys: set[str] = set()
    depth = 1
    i = open_brace_idx + 1
    in_str: str | None = None
    n = len(block)
    while i < n and depth > 0:
        ch = block[i]
        if in_str is not None:
            if ch == "\\" and in_str != "`":
                i += 2
                continue
            if ch == in_str:
                in_str = None
        else:
            if ch == "/" and i + 1 < n and block[i + 1] == "/":
                nl = block.find("\n", i)
                i = n if nl == -1 else nl
                continue
            if ch in ('"', "`"):
                if depth == 1 and ch == '"':
                    km = re.match(r'"([A-Za-z0-9_.-]+)"\s*:', block[i:])
                    if km:
                        keys.add(km.group(1))
                        i += km.end()
                        continue
                in_str = ch
            elif ch == "{":
                depth += 1
            elif ch == "}":
                depth -= 1
        i += 1
    return keys


def extract_mcp_tool_schemas(mcpserver_dir: pathlib.Path) -> dict[str, set[str]]:
    """Scan non-test Go files in backend/internal/mcpserver for mq_* tools and their InputSchema property keys."""
    funcs = _extract_go_functions(mcpserver_dir)
    helper_props: dict[str, set[str]] = {}
    helper_cond_props: dict[str, list[tuple[str, str]]] = {}

    for _, fname, _, body in funcs:
        if "toolDefinition" in body:
            continue
        pm = re.search(r"map\[string\]any\{", body)
        if not pm:
            continue
        keys = _extract_top_level_map_keys(body, pm.end() - 1)
        conds = [
            (cm.group(1), cm.group(2))
            for cm in re.finditer(r'if\s+(\w+)\s*\{\s*\w+\["([A-Za-z0-9_.-]+)"\]\s*=', body)
        ]
        helper_props[fname] = keys
        helper_cond_props[fname] = conds

    tools: dict[str, set[str]] = {}
    for _, _, _, body in funcs:
        if "Name:" not in body or "mq_" not in body:
            continue
        local_schemas: dict[str, set[str]] = {}
        for cm in re.finditer(r"(\w+)\s*:=\s*func\([^)]*\)\s*map\[string\]any\s*\{", body):
            cname = cm.group(1)
            sub = body[cm.end() :]
            pm = re.search(r'"properties":\s*map\[string\]any\{', sub)
            if pm:
                local_schemas[cname] = _extract_top_level_map_keys(sub, pm.end() - 1)

        local_props: dict[str, set[str]] = {}
        for vm in re.finditer(r"(\w+)\s*:=\s*(\w+)\(([^)]*)\)", body):
            vname, hname, argstr = vm.group(1), vm.group(2), vm.group(3).strip()
            if hname in helper_props:
                props = set(helper_props[hname])
                if argstr == "true":
                    for _, key in helper_cond_props.get(hname, []):
                        props.add(key)
                local_props[vname] = props
        for am in re.finditer(r'(\w+)\["([A-Za-z0-9_.-]+)"\]\s*=', body):
            if am.group(1) in local_props:
                local_props[am.group(1)].add(am.group(2))

        matches = list(MCP_TOOL_NAME_RE.finditer(body))
        for idx, m in enumerate(matches):
            tname = m.group(1)
            end = matches[idx + 1].start() if idx + 1 < len(matches) else len(body)
            block = body[m.start() : end]
            isc = re.search(r"InputSchema:\s*(\w+)\(\)", block)
            if isc and isc.group(1) in local_schemas:
                tools[tname] = set(local_schemas[isc.group(1)])
                continue
            pv = re.search(r'"properties":\s*(\w+)\s*,', block)
            if pv and pv.group(1) in local_props:
                tools[tname] = set(local_props[pv.group(1)])
                continue
            pm = re.search(r'"properties":\s*map\[string\]any\{', block)
            if pm:
                tools[tname] = _extract_top_level_map_keys(block, pm.end() - 1)
            else:
                tools[tname] = set()

    return tools


def extract_mcp_tool_names(mcpserver_dir: pathlib.Path) -> set[str]:
    """Scan non-test Go files in backend/internal/mcpserver for registered mq_* tool names."""
    return set(extract_mcp_tool_schemas(mcpserver_dir).keys())


def extract_cli_commands_and_flags(cli_dir: pathlib.Path) -> tuple[set[str], dict[str, set[str]]]:
    """Scan non-test Go files in backend/cmd/mergerail for dispatchCommand roots and FlagSet commands/flags."""
    funcs = _extract_go_functions(cli_dir)
    root_cmds: set[str] = set()
    cmd_flags: dict[str, set[str]] = {}
    helper_flagsets: dict[str, tuple[str, list[str], set[str]]] = {}

    for _, fname, params, body in funcs:
        if fname == "dispatchCommand":
            for line in body.splitlines():
                code = line.split("//", 1)[0]
                case_match = CASE_LINE_RE.match(code)
                if case_match:
                    for cmd in QUOTED_STRING_RE.findall(case_match.group(1)):
                        root_cmds.add(cmd)
        m = FLAGSET_RE.search(body)
        if not m:
            continue
        fs_var, fs_expr = m.group(1), m.group(2).strip()
        flags = set(
            re.findall(
                rf'\b{re.escape(fs_var)}\.(?:String|Bool|Int|Int64|Uint|Uint64|Float64|Duration)(?:Var)?\(\s*(?:&[A-Za-z0-9_.]+\s*,\s*)?"([^"]+)"',
                body,
            )
        )
        lit = re.fullmatch(r'"([^"]+)"', fs_expr)
        if lit:
            cmd_flags.setdefault(lit.group(1), set()).update(flags)
            continue
        assigned = re.findall(rf'\b{re.escape(fs_expr)}\s*:?=\s*"([^"]+)"', body)
        if assigned:
            for a in assigned:
                cmd_flags.setdefault(a, set()).update(flags)
        else:
            helper_flagsets[fname] = (fs_expr, params, flags)

    all_bodies = "\n".join(b for _, _, _, b in funcs)
    for helper_name, (fs_expr, params, flags) in helper_flagsets.items():
        if fs_expr in params:
            pidx = params.index(fs_expr)
            for cm in re.finditer(rf"\b{re.escape(helper_name)}\s*\(([^)]*)\)", all_bodies):
                call_args = [a.strip() for a in cm.group(1).split(",")]
                if pidx < len(call_args):
                    lm = re.fullmatch(r'"([^"]+)"', call_args[pidx])
                    if lm:
                        cmd_flags.setdefault(lm.group(1), set()).update(flags)
        pm = re.fullmatch(r'"([^"]+)"\s*\+\s*(\w+)', fs_expr)
        if pm and pm.group(2) in params:
            prefix, pname = pm.group(1), pm.group(2)
            pidx = params.index(pname)
            for _, _, _, cbody in funcs:
                if helper_name not in cbody:
                    continue
                cur_cases: list[str] = []
                for line in cbody.splitlines():
                    code = line.split("//", 1)[0]
                    cm_case = CASE_LINE_RE.match(code)
                    if cm_case:
                        cur_cases = QUOTED_STRING_RE.findall(cm_case.group(1))
                    call_m = re.search(rf"\b{re.escape(helper_name)}\s*\(([^)]*)\)", code)
                    if call_m:
                        call_args = [a.strip() for a in call_m.group(1).split(",")]
                        if pidx < len(call_args):
                            arg_expr = call_args[pidx]
                            lm = re.fullmatch(r'"([^"]+)"', arg_expr)
                            if lm:
                                cmd_flags.setdefault(prefix + lm.group(1), set()).update(flags)
                            elif cur_cases:
                                for c in cur_cases:
                                    cmd_flags.setdefault(prefix + c, set()).update(flags)

    return root_cmds, cmd_flags


def extract_cli_root_commands(cli_dir: pathlib.Path) -> set[str]:
    """Scan non-test Go files in backend/cmd/mergerail for commands dispatched by dispatchCommand."""
    roots, _ = extract_cli_commands_and_flags(cli_dir)
    return roots


def _string_list(entry: dict, key: str, op_id: str, violations: list[Violation]) -> list[str]:
    raw = entry.get(key)
    if raw is None:
        return []
    if not isinstance(raw, list) or not all(isinstance(item, str) and item.strip() for item in raw):
        violations.append(
            Violation("invalid-operation-entry", op_id, f"`{key}` must be a list of non-empty strings")
        )
        return []
    return [item.strip() for item in raw]


def _string_dict(entry: dict, key: str, op_id: str, violations: list[Violation]) -> dict[str, str]:
    raw = entry.get(key)
    if raw is None:
        return {}
    if not isinstance(raw, dict) or not all(
        isinstance(k, str) and k.strip() and isinstance(v, str) and v.strip() for k, v in raw.items()
    ):
        violations.append(
            Violation("invalid-operation-entry", op_id, f"`{key}` must be an object mapping non-empty strings to strings")
        )
        return {}
    return {k.strip(): v.strip() for k, v in raw.items()}


def _split_cli_mapping(cli_cmd: str) -> tuple[str, str, list[str]]:
    tokens = cli_cmd.strip().split()
    cmd_parts = [t for t in tokens if not t.startswith("--")]
    inline_flags = [t[2:] for t in tokens if t.startswith("--")]
    root = cmd_parts[0] if cmd_parts else ""
    cmd_key = " ".join(cmd_parts)
    return root, cmd_key, inline_flags


def check_ai_native_parity(
    repo_root: pathlib.Path,
    manifest_path: pathlib.Path,
    openapi_path: pathlib.Path | None = None,
    mcpserver_dir: pathlib.Path | None = None,
    cli_dir: pathlib.Path | None = None,
) -> list[Violation]:
    violations: list[Violation] = []
    openapi_file = openapi_path or (repo_root / "openapi" / "openapi.yaml")
    mcp_dir = mcpserver_dir or (repo_root / "backend" / "internal" / "mcpserver")
    cmd_dir = cli_dir or (repo_root / "backend" / "cmd" / "mergerail")

    if not openapi_file.is_file():
        return [Violation("openapi-missing", str(openapi_file), "OpenAPI spec not found")]
    if not manifest_path.is_file():
        return [Violation("manifest-missing", str(manifest_path), "AI-native parity manifest not found")]
    if not mcp_dir.is_dir():
        return [Violation("mcpserver-dir-missing", str(mcp_dir), "mcpserver directory not found")]
    if not cmd_dir.is_dir():
        return [Violation("cli-dir-missing", str(cmd_dir), "cmd/mergerail directory not found")]

    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        return [Violation("manifest-invalid-json", str(manifest_path), f"failed to parse manifest: {exc}")]

    if not isinstance(manifest, dict):
        return [Violation("manifest-invalid", str(manifest_path), "manifest root must be a JSON object")]

    operations = manifest.get("operations")
    exemptions = manifest.get("exemptions")
    if not isinstance(operations, dict):
        violations.append(Violation("manifest-invalid", "operations", "`operations` must be a JSON object"))
        operations = {}
    if not isinstance(exemptions, dict):
        violations.append(Violation("manifest-invalid", "exemptions", "`exemptions` must be a JSON object"))
        exemptions = {}

    openapi_ops = extract_openapi_operations(openapi_file)
    if not openapi_ops:
        violations.append(Violation("openapi-empty", str(openapi_file), "no operationId entries found in OpenAPI spec"))
        return violations

    mcp_schemas = extract_mcp_tool_schemas(mcp_dir)
    cli_roots, cli_cmd_flags = extract_cli_commands_and_flags(cmd_dir)

    # Guard against colliding MCP preview fields across all registered tools.
    for tool_name, props in sorted(mcp_schemas.items()):
        for bad_field in sorted(props & FORBIDDEN_MCP_COLLIDING_FIELDS):
            violations.append(
                Violation(
                    code="colliding-mcp-preview-field",
                    target=tool_name,
                    message=f"MCP tool {tool_name!r} defines colliding field {bad_field!r}; use `preview_only` for preview mode and `dry_run` for policy dry-run",
                )
            )

    openapi_op_ids = set(openapi_ops.keys())
    op_keys = set(operations.keys())
    ex_keys = set(exemptions.keys())

    for op_id in sorted(op_keys & ex_keys):
        violations.append(
            Violation("duplicate-mapping", op_id, "operationId appears in both `operations` and `exemptions`")
        )

    covered = op_keys | ex_keys
    for op_id in sorted(openapi_op_ids - covered):
        violations.append(
            Violation(
                "missing-operation",
                op_id,
                "OpenAPI operationId is missing from ai-native-parity.json (add CLI+MCP parity or documented exemption)",
            )
        )
    for op_id in sorted(op_keys - openapi_op_ids):
        violations.append(
            Violation("stale-operation", op_id, "manifest `operations` entry does not exist in openapi/openapi.yaml")
        )
    for op_id in sorted(ex_keys - openapi_op_ids):
        violations.append(
            Violation("stale-exemption", op_id, "manifest `exemptions` entry does not exist in openapi/openapi.yaml")
        )

    # Track shared MCP tools and shared CLI subcommands across operations.
    mcp_tool_ops: dict[str, list[str]] = {}
    cli_cmd_ops: dict[str, list[str]] = {}
    parsed_entries: dict[str, dict[str, object]] = {}

    for op_id in sorted(op_keys):
        entry = operations[op_id]
        if not isinstance(entry, dict):
            violations.append(Violation("invalid-operation-entry", op_id, "operation entry must be a JSON object"))
            continue
        cli_cmd = entry.get("cli")
        mcp_tool = entry.get("mcp")

        cli_key = ""
        inline_flags: list[str] = []
        if not isinstance(cli_cmd, str) or not cli_cmd.strip():
            violations.append(Violation("missing-cli-mapping", op_id, "operation entry requires a non-empty `cli` command"))
        else:
            cli_root, cli_key, inline_flags = _split_cli_mapping(cli_cmd)
            if cli_root not in cli_roots:
                violations.append(
                    Violation(
                        "unknown-cli-command",
                        op_id,
                        f"mapped CLI root command {cli_root!r} (from {cli_cmd!r}) not found in dispatchCommand()",
                    )
                )
            elif cli_key not in cli_cmd_flags:
                violations.append(
                    Violation(
                        "unknown-cli-subcommand",
                        op_id,
                        f"mapped CLI subcommand {cli_key!r} (from {cli_cmd!r}) not found in flag.NewFlagSet() declarations",
                    )
                )
            else:
                cli_cmd_ops.setdefault(cli_key, []).append(op_id)
                for flag_name in inline_flags:
                    if flag_name not in cli_cmd_flags[cli_key]:
                        violations.append(
                            Violation(
                                "unknown-cli-flag",
                                op_id,
                                f"mapped CLI inline flag --{flag_name} not registered on {cli_key!r}",
                            )
                        )

        tool_name = ""
        if not isinstance(mcp_tool, str) or not mcp_tool.strip():
            violations.append(Violation("missing-mcp-mapping", op_id, "operation entry requires a non-empty `mcp` tool name"))
        else:
            tool_name = mcp_tool.strip()
            if tool_name not in mcp_schemas:
                violations.append(
                    Violation(
                        "unknown-mcp-tool",
                        op_id,
                        f"mapped MCP tool {tool_name!r} not found in backend/internal/mcpserver/*.go",
                    )
                )
            else:
                mcp_tool_ops.setdefault(tool_name, []).append(op_id)

        parsed_entries[op_id] = {
            "cli_key": cli_key,
            "inline_flags": set(inline_flags),
            "mcp_tool": tool_name,
            "mcp_omit": set(_string_list(entry, "mcpOmitFields", op_id, violations)),
            "mcp_extra": set(_string_list(entry, "mcpExtraFields", op_id, violations)),
            "cli_omit": set(_string_list(entry, "cliOmitFields", op_id, violations)),
            "cli_positional": set(_string_list(entry, "cliPositional", op_id, violations)),
            "cli_aliases": _string_dict(entry, "cliAliases", op_id, violations),
            "cli_extra": set(_string_list(entry, "cliExtraFlags", op_id, violations)),
        }

    # Validate MCP tool input schema fields against OpenAPI.
    for op_id in sorted(op_keys & openapi_op_ids):
        if op_id not in parsed_entries:
            continue
        p = parsed_entries[op_id]
        tool_name = str(p["mcp_tool"])
        if not tool_name or tool_name not in mcp_schemas:
            continue
        op = openapi_ops[op_id]
        expected = op.expected_mcp_fields
        omit: set[str] = p["mcp_omit"]  # type: ignore[assignment]
        for stale in sorted(omit - expected):
            violations.append(
                Violation(
                    "stale-parity-override",
                    op_id,
                    f"mcpOmitFields entry {stale!r} does not exist in OpenAPI inputs for {op_id}",
                )
            )
        actual = mcp_schemas[tool_name]
        for missing in sorted((expected - omit) - actual):
            violations.append(
                Violation(
                    "missing-mcp-schema-field",
                    f"{op_id} -> {tool_name}",
                    f"OpenAPI field {missing!r} is missing from MCP tool {tool_name!r} inputSchema.properties",
                )
            )

    # Check for undocumented extra fields on MCP tools (aggregating across shared ops like mq_list_queues).
    for tool_name, op_ids in sorted(mcp_tool_ops.items()):
        allowed_fields = set(ALLOWED_MCP_EXTENSION_FIELDS)
        for op_id in op_ids:
            if op_id in openapi_ops:
                allowed_fields |= openapi_ops[op_id].expected_mcp_fields
            if op_id in parsed_entries:
                allowed_fields |= parsed_entries[op_id]["mcp_extra"]  # type: ignore[arg-type]
        for extra in sorted(mcp_schemas[tool_name] - allowed_fields):
            violations.append(
                Violation(
                    "unknown-mcp-schema-field",
                    tool_name,
                    f"MCP tool {tool_name!r} inputSchema property {extra!r} does not match OpenAPI inputs for {op_ids}",
                )
            )

    # Validate CLI flags against OpenAPI query/body fields.
    for op_id in sorted(op_keys & openapi_op_ids):
        if op_id not in parsed_entries:
            continue
        p = parsed_entries[op_id]
        cli_key = str(p["cli_key"])
        if not cli_key or cli_key not in cli_cmd_flags:
            continue
        op = openapi_ops[op_id]
        expected_fields = op.expected_cli_fields
        omit: set[str] = p["cli_omit"]  # type: ignore[assignment]
        positional: set[str] = p["cli_positional"]  # type: ignore[assignment]
        aliases: dict[str, str] = p["cli_aliases"]  # type: ignore[assignment]
        extra_flags: set[str] = p["cli_extra"]  # type: ignore[assignment]
        actual_flags = cli_cmd_flags[cli_key]

        for stale in sorted((omit | positional | set(aliases.keys())) - expected_fields):
            violations.append(
                Violation(
                    "stale-parity-override",
                    op_id,
                    f"CLI field override {stale!r} does not exist in OpenAPI inputs for {op_id}",
                )
            )
        for openapi_field, flag_name in sorted(aliases.items()):
            if flag_name not in actual_flags:
                violations.append(
                    Violation(
                        "unknown-cli-flag",
                        f"{op_id} -> {cli_key}",
                        f"cliAliases maps {openapi_field!r} -> --{flag_name}, which is not registered on {cli_key!r}",
                    )
                )
        for extra_flag in sorted(extra_flags - actual_flags):
            violations.append(
                Violation(
                    "unknown-cli-flag",
                    f"{op_id} -> {cli_key}",
                    f"cliExtraFlags lists --{extra_flag}, which is not registered on {cli_key!r}",
                )
            )
        for field in sorted(expected_fields - omit - positional):
            expected_flag = aliases.get(field, field.replace("_", "-"))
            if expected_flag not in actual_flags:
                violations.append(
                    Violation(
                        "missing-cli-flag",
                        f"{op_id} -> {cli_key}",
                        f"OpenAPI field {field!r} has no CLI flag --{expected_flag} on {cli_key!r}",
                    )
                )

    # Check for undocumented extra CLI flags (aggregating across shared subcommands like `queues list`).
    for cli_key, op_ids in sorted(cli_cmd_ops.items()):
        allowed_flags = set(GLOBAL_CLI_FLAGS)
        for op_id in op_ids:
            if op_id in openapi_ops:
                op = openapi_ops[op_id]
                aliases = parsed_entries[op_id]["cli_aliases"]  # type: ignore[assignment]
                for field in op.expected_cli_fields:
                    allowed_flags.add(aliases.get(field, field.replace("_", "-")))
                for pp in op.path_params:
                    allowed_flags.add(pp.replace("_", "-"))
            if op_id in parsed_entries:
                allowed_flags |= parsed_entries[op_id]["inline_flags"]  # type: ignore[arg-type]
                allowed_flags |= parsed_entries[op_id]["cli_extra"]  # type: ignore[arg-type]
        for extra in sorted(cli_cmd_flags[cli_key] - allowed_flags):
            violations.append(
                Violation(
                    "extra-cli-flag",
                    cli_key,
                    f"CLI subcommand {cli_key!r} registers flag --{extra} not mapped to OpenAPI inputs for {op_ids}",
                )
            )

    # Validate exemption entries.
    for op_id in sorted(ex_keys):
        entry = exemptions[op_id]
        if not isinstance(entry, dict):
            violations.append(Violation("invalid-exemption", op_id, "exemption entry must be a JSON object"))
            continue
        category = entry.get("category")
        reason = entry.get("reason")
        if not isinstance(category, str) or category not in ALLOWED_EXEMPTION_CATEGORIES:
            violations.append(
                Violation(
                    "invalid-exemption-category",
                    op_id,
                    f"exemption category {category!r} must be one of {sorted(ALLOWED_EXEMPTION_CATEGORIES)}",
                )
            )
        if not isinstance(reason, str) or not reason.strip():
            violations.append(
                Violation("empty-exemption-reason", op_id, "exemption requires a non-empty concrete `reason`")
            )

    return violations


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Verify 100% AI-Native Parity (OpenAPI <-> CLI + MCP).")
    parser.add_argument("--repo-root", default=str(repo_root_default()), help="Repository root directory")
    parser.add_argument(
        "--manifest",
        default="checks/backend/ai-native-parity.json",
        help="Path to ai-native-parity.json",
    )
    args = parser.parse_args(argv)

    repo_root = pathlib.Path(args.repo_root).resolve()
    manifest_path = (
        pathlib.Path(args.manifest)
        if pathlib.Path(args.manifest).is_absolute()
        else (repo_root / args.manifest).resolve()
    )

    violations = check_ai_native_parity(repo_root, manifest_path)
    if violations:
        print(f"✗ AI-Native Parity check failed with {len(violations)} violation(s):", file=sys.stderr)
        for v in violations:
            print(f"  [{v.code}] {v.target} — {v.message}", file=sys.stderr)
        return 1

    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    op_count = len(manifest.get("operations", {}))
    ex_count = len(manifest.get("exemptions", {}))
    print(
        f"✓ AI-Native Parity passed ({op_count} operational endpoints mapped to CLI subcommands/flags + MCP tool schemas, {ex_count} documented exemptions, 0 violations)"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
