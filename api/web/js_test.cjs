"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const app = fs.readFileSync(path.join(__dirname, "static/js/app.js"), "utf8");
const docs = fs.readFileSync(path.join(__dirname, "static/js/docs.js"), "utf8");

// makeElement is a minimal DOM node stub used by the rendering helpers.
function makeElement(tagName) {
  return {
    tagName,
    className: "",
    textContent: "",
    title: "",
    hidden: false,
    value: "",
    max: "",
    required: false,
    children: [],
    append(...children) {
      this.children.push(...children);
    },
    replaceChildren(...children) {
      this.children = [...children];
    },
    addEventListener() {},
  };
}

function contextFor(baseURI) {
  const elements = new Map();
  const document = {
    baseURI,
    createElement: makeElement,
    getElementById(id) {
      if (!elements.has(id)) {
        const element = makeElement("div");
        if (id === "endpoint") element.value = "/articles";
        if (id === "limit") element.value = "10";
        elements.set(id, element);
      }
      return elements.get(id);
    },
  };
  const context = vm.createContext({
    document,
    localStorage: { getItem() { return null; } },
    URL,
    URLSearchParams,
  });
  return { context, elements };
}

for (const prefix of ["", "/go-news"]) {
  test(`explorer requests use the ${prefix || "root"} prefix`, () => {
    const { context, elements } = contextFor(`http://example.test${prefix}/`);
    vm.runInContext(app, context);

    assert.equal(vm.runInContext("buildRequest()", context), `${prefix}/articles?count=10`);
    elements.get("endpoint").value = "/articles/recent";
    assert.equal(vm.runInContext("buildRequest()", context), `${prefix}/articles/recent?limit=10`);
    elements.get("endpoint").value = "/search";
    elements.get("query").value = "breaking news";
    assert.equal(vm.runInContext("buildRequest()", context), `${prefix}/search?q=breaking+news&limit=10`);
    elements.get("endpoint").value = "/summary";
    elements.get("query").value = "football";
    assert.equal(vm.runInContext("buildRequest()", context), `${prefix}/summary?prompt=football&count=10`);
    elements.get("query").value = "";
    assert.equal(vm.runInContext("buildRequest()", context), `${prefix}/summary?count=10`);
  });

  test(`summary endpoint exposes an optional prompt and caps the count`, () => {
    const { context, elements } = contextFor(`http://example.test${prefix}/`);
    vm.runInContext(app, context);

    elements.get("endpoint").value = "/summary";
    vm.runInContext("syncEndpointFields()", context);

    assert.equal(elements.get("query-field").hidden, false);
    assert.equal(elements.get("query").required, false);
    assert.equal(elements.get("query-label").textContent, "Focus topic (optional)");
    assert.match(elements.get("query-hint").textContent, /prompt/);
    assert.equal(elements.get("limit").max, "20");
    assert.equal(elements.get("limit-label").textContent, "Count");
    assert.equal(elements.get("request-url").textContent, `${prefix}/summary?count=10`);
  });

  test(`summary rendering shows paragraphs and metadata`, () => {
    const { context, elements } = contextFor(`http://example.test${prefix}/`);
    vm.runInContext(app, context);

    const payload = {
      summary: "First paragraph.\n\nSecond\nparagraph.",
      article_count: 2,
      focus_topic: "football",
      generated_at: "2026-12-27T10:00:00Z",
    };
    const ok = vm.runInContext(`renderSummary(${JSON.stringify(payload)})`, context);

    assert.equal(ok, true);
    const card = elements.get("results").children[0];
    assert.equal(card.className, "card");

    const [header, meta, ...paragraphs] = card.children;
    assert.equal(header.children[0].textContent, "Summary");
    assert.equal(header.children[1].textContent, "2 articles");
    assert.match(meta.textContent, /2 articles/);
    assert.match(meta.textContent, /topic: football/);
    assert.match(meta.textContent, /generated /);
    assert.deepEqual(
      paragraphs.map((p) => p.textContent),
      ["First paragraph.", "Second\nparagraph."]
    );
    assert.deepEqual(paragraphs.map((p) => p.className), ["summary-text", "summary-text"]);
  });

  test(`summary rendering reports an unexpected payload`, () => {
    const { context, elements } = contextFor(`http://example.test${prefix}/`);
    vm.runInContext(app, context);

    const ok = vm.runInContext("renderSummary(null)", context);

    assert.equal(ok, false);
    const notice = elements.get("results").children[0];
    assert.equal(notice.className, "notice error");
    assert.equal(notice.textContent, "The response did not contain a summary.");
  });

  test(`docs request the spec under the ${prefix || "root"} prefix`, () => {
    const { context } = contextFor(`http://example.test${prefix}/docs/`);
    let requested;
    context.fetch = (url) => {
      requested = url;
      return new Promise(() => {});
    };
    vm.runInContext(docs, context);

    assert.equal(requested, `${prefix}/openapi.json`);
  });
}
