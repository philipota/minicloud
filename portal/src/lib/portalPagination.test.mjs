import { test } from "node:test";
import assert from "node:assert/strict";
import { createPageMeta, pageRequestParams, updatePageMeta } from "./portalPagination.ts";

test("server pagination requests use limit then cursor/offset and keep last page metadata", () => {
  const first = createPageMeta(10);
  const firstParams = pageRequestParams(first, false);
  assert.equal(firstParams.get("limit"), "10");
  assert.equal(firstParams.get("cursor"), null);
  assert.equal(firstParams.get("offset"), null);

  const afterFirst = updatePageMeta(
    { items: new Array(10).fill(0), total: 23, hasMore: true, nextCursor: "abc", limit: 10, offset: 0 },
    first,
    false,
  );
  assert.equal(afterFirst.total, 23);
  assert.equal(afterFirst.hasMore, true);
  assert.equal(afterFirst.nextCursor, "abc");

  const secondParams = pageRequestParams(afterFirst, true);
  assert.equal(secondParams.get("limit"), "10");
  assert.equal(secondParams.get("cursor"), "abc");
  assert.equal(secondParams.get("offset"), null);

  const afterSecond = updatePageMeta(
    { items: new Array(10).fill(0), total: 23, hasMore: true, nextCursor: "def", limit: 10, offset: 10 },
    afterFirst,
    true,
  );
  assert.equal(afterSecond.offset, 10);

  const afterLast = updatePageMeta(
    { items: new Array(3).fill(0), total: 23, hasMore: false, limit: 10, offset: 20 },
    afterSecond,
    true,
  );
  assert.equal(afterLast.hasMore, false);
  assert.equal(afterLast.nextCursor, "");
});

test("server pagination falls back to offset when cursor is absent", () => {
  const page = { ...createPageMeta(10), total: 30, hasMore: true };
  const params = pageRequestParams(page, true);
  assert.equal(params.get("offset"), "10");
  assert.equal(params.get("cursor"), null);
});
