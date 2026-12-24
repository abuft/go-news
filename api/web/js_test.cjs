"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const app = fs.readFileSync(path.join(__dirname, "static/js/app.js"), "utf8");
const docs = fs.readFileSync(path.join(__dirname, "static/js/docs.js"), "utf8");

function contextFor(baseURI) {
  const elements = new Map();
  const document = {
    baseURI,
    getElementById(id) {
      if (!elements.has(id)) {
        elements.set(id, {
          value: id === "endpoint" ? "/articles" : id === "limit" ? "10" : "",
          addEventListener() {},
        });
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
