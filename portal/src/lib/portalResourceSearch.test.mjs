import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createResourcePage,
  resourceFilterChanged,
  resourcePageFromResponse,
  resourceRequestParams,
} from "./portalResourceSearch.ts";

test("resource query change resets page/results metadata and blocks load-more", () => {
  let page = resourcePageFromResponse(
    { items: [{ uid: "a" }], total: 100, hasMore: true, nextCursor: "cursor-old", limit: 25 },
    { append: false, query: "old", type: "db/postgresql", limit: 25 },
  );
  assert.equal(page.nextCursor, "cursor-old");
  assert.equal(page.hasMore, true);

  assert.equal(resourceFilterChanged(page, "old", "db/postgresql", "new", "db/postgresql"), true);

  // Simulate Portal.searchResources on a query change.
  page = createResourcePage(page.limit, "new", "db/postgresql");
  assert.equal(page.offset, 0);
  assert.equal(page.total, 0);
  assert.equal(page.hasMore, false);
  assert.equal(page.nextCursor, "");
  assert.equal(page.query, "new");

  // Load-more must be blocked while there is no page for the new query.
  const blocked = resourceRequestParams({
    page,
    append: true,
    query: "new",
    type: "db/postgresql",
    subscriptionUid: "sub-1",
  });
  assert.equal(blocked, null);

  // The first request for the new query must not carry the previous cursor/offset.
  const first = resourceRequestParams({
    page,
    append: false,
    query: "new",
    type: "db/postgresql",
    subscriptionUid: "sub-1",
  });
  assert.ok(first);
  assert.equal(first.get("q"), "new");
  assert.equal(first.get("limit"), "25");
  assert.equal(first.get("summary"), "true");
  assert.equal(first.get("cursor"), null);
  assert.equal(first.get("offset"), null);
});

test("resource load-more refuses a page tied to a different query/type and uses matching cursor", () => {
  const page = resourcePageFromResponse(
    { items: [{ uid: "a" }], total: 10, hasMore: true, nextCursor: "cursor-old", limit: 25 },
    { append: false, query: "old", type: "", limit: 25 },
  );
  const mismatched = resourceRequestParams({ page, append: true, query: "new", type: "" });
  assert.equal(mismatched, null, "must not combine new query with old page cursor");

  const matching = resourceRequestParams({ page, append: true, query: "old", type: "" });
  assert.ok(matching);
  assert.equal(matching.get("q"), "old");
  assert.equal(matching.get("cursor"), "cursor-old");

  const next = resourcePageFromResponse(
    { items: [{ uid: "b" }], total: 10, hasMore: false, limit: 25, offset: 25 },
    { previous: page, append: true, query: "old", type: "", limit: 25 },
  );
  assert.equal(next.offset, 25);
  assert.equal(next.hasMore, false);
  assert.equal(next.total, 10);
  assert.equal(next.query, "old");

  // Offset fallback is used when the server does not return a cursor.
  const noCursorPage = { ...page, nextCursor: "", hasMore: true };
  const offsetReq = resourceRequestParams({ page: noCursorPage, append: true, query: "old", type: "" });
  if (!offsetReq) throw new Error("offset request was unexpectedly blocked");
  assert.equal(offsetReq.get("offset"), "25");
  assert.equal(offsetReq.get("cursor"), null);
});
