"use strict";

const titleEl = document.getElementById("api-title");
const descriptionEl = document.getElementById("api-description");
const versionEl = document.getElementById("api-version");
const statusEl = document.getElementById("docs-status");
const pathsEl = document.getElementById("paths");
const schemasEl = document.getElementById("schemas");

const HTTP_METHODS = ["get", "put", "post", "delete", "patch", "head", "options", "trace"];

let spec = null;

// el creates an element with an optional class and text content. Spec-provided
// strings always go through textContent, never innerHTML.
function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = text;
  return node;
}

function isDomNode(value) {
  return Boolean(value) && typeof value === "object" && typeof value.nodeType === "number";
}

function setStatus(text, kind) {
  statusEl.textContent = text;
  statusEl.className = "status" + (kind ? ` ${kind}` : "");
}

function refName(ref) {
  return String(ref).split("/").pop();
}

function resolveRef(ref) {
  const parts = String(ref).replace(/^#\//, "").split("/");
  let node = spec;

  for (const part of parts) {
    if (node === null || node === undefined) return null;
    node = node[part.replace(/~1/g, "/").replace(/~0/g, "~")];
  }

  return node;
}

// deref follows local $ref entries in the served OpenAPI JSON.
function deref(node) {
  let current = node;

  for (let i = 0; current && current.$ref && i < 20; i += 1) {
    current = resolveRef(current.$ref);
  }

  return current;
}

function schemaLabel(schema) {
  if (!schema) return "unknown";
  if (schema.$ref) return refName(schema.$ref);
  if (schema.type === "array") return `array<${schemaLabel(schema.items)}>`;

  let label = schema.type || "object";
  if (schema.format) label += ` (${schema.format})`;
  if (schema.nullable) label += " | null";

  return label;
}

function table(headers, rows) {
  const node = el("table", "table");
  const thead = el("thead");
  const headRow = el("tr");

  for (const header of headers) {
    headRow.append(el("th", "", header));
  }
  thead.append(headRow);
  node.append(thead);

  const tbody = el("tbody");
  for (const row of rows) {
    const tr = el("tr");

    for (const cell of row) {
      const td = el("td");
      if (isDomNode(cell)) {
        td.append(cell);
      } else if (Array.isArray(cell)) {
        td.append(...cell.filter(isDomNode));
      } else {
        td.textContent = cell === undefined || cell === null ? "" : String(cell);
      }
      tr.append(td);
    }

    tbody.append(tr);
  }
  node.append(tbody);

  return node;
}

function renderSummary() {
  const info = spec.info || {};

  titleEl.textContent = info.title || "API documentation";
  descriptionEl.textContent = info.description || "";
  versionEl.textContent = `v${info.version || "?"} · OpenAPI ${spec.openapi || "?"}`;
  document.title = `${titleEl.textContent} documentation`;
}

function renderOperation(path, method, op) {
  const block = el("article", "operation");

  const heading = el("div", "operation-heading");
  heading.append(el("span", `method ${method}`, method.toUpperCase()));
  heading.append(el("code", "path", path));
  if (op.operationId) heading.append(el("span", "operation-id", op.operationId));
  block.append(heading);

  if (op.summary) block.append(el("p", "operation-summary", op.summary));
  if (op.description) block.append(el("p", "operation-description", op.description));

  const parameters = (op.parameters || []).map(deref).filter(Boolean);
  if (parameters.length > 0) {
    block.append(el("p", "subheading", "Parameters"));
    block.append(table(
      ["Name", "In", "Required", "Schema", "Description"],
      parameters.map((param) => [
        el("code", "", param.name),
        param.in,
        param.required ? "yes" : "no",
        schemaLabel(param.schema),
        param.description || "",
      ]),
    ));
  }

  const responses = Object.entries(op.responses || {}).map(([status, ref]) => {
    const response = deref(ref) || {};
    const content = response.content || {};
    const bodies = Object.entries(content).map(
      ([type, media]) => `${type}: ${schemaLabel(media && media.schema)}`,
    );

    return [status, response.description || "", bodies.join("\n") || "—"];
  });

  if (responses.length > 0) {
    block.append(el("p", "subheading", "Responses"));
    block.append(table(["Status", "Description", "Content"], responses));
  }

  return block;
}

function renderPaths() {
  const entries = Object.entries(spec.paths || {});
  if (entries.length === 0) {
    pathsEl.append(el("p", "notice", "The OpenAPI document does not define any paths."));
    return;
  }

  for (const [path, item] of entries) {
    const group = el("section", "endpoint-group");
    group.append(el("h3", "endpoint-path", path));

    for (const method of HTTP_METHODS) {
      if (item[method]) group.append(renderOperation(path, method, item[method]));
    }

    pathsEl.append(group);
  }
}

function renderSchemas() {
  const schemas = (spec.components && spec.components.schemas) || {};
  const entries = Object.entries(schemas);

  if (entries.length === 0) {
    schemasEl.append(el("p", "notice", "The OpenAPI document does not define any schemas."));
    return;
  }

  for (const [name, ref] of entries) {
    const schema = deref(ref) || {};
    const card = el("article", "schema");
    card.append(el("h3", "", name));
    if (schema.description) card.append(el("p", "meta", schema.description));

    const required = new Set(schema.required || []);
    const properties = Object.entries(schema.properties || {});

    if (properties.length > 0) {
      card.append(table(
        ["Property", "Schema", "Description"],
        properties.map(([prop, propSchema]) => [
          required.has(prop) ? `${prop} *` : prop,
          schemaLabel(propSchema),
          (deref(propSchema) || {}).description || "",
        ]),
      ));
    }

    schemasEl.append(card);
  }
}

async function load() {
  const specURL = new URL("../openapi.json", document.baseURI).pathname;
  try {
    const response = await fetch(specURL, { headers: { Accept: "application/json" } });
    if (!response.ok) {
      throw new Error(`HTTP ${response.status} ${response.statusText}`);
    }

    spec = await response.json();
    renderSummary();
    renderPaths();
    renderSchemas();

    const pathCount = Object.keys(spec.paths || {}).length;
    setStatus(`Loaded ${pathCount} paths · OpenAPI ${spec.openapi}`, "ok");
  } catch (error) {
    setStatus(`Failed to load ${specURL}: ${error.message}`, "error");
    pathsEl.append(el("p", "notice error", "Could not render the API documentation."));
  }
}

load();
