export type ResourcePage = {
  limit: number;
  offset: number;
  total: number;
  hasMore: boolean;
  nextCursor: string;
  query: string;
  type: string;
};

export function normalizeFilter(value: unknown): string {
  return String(value ?? "");
}

export function createResourcePage(limit = 25, query = "", type = ""): ResourcePage {
  return {
    limit,
    offset: 0,
    total: 0,
    hasMore: false,
    nextCursor: "",
    query: normalizeFilter(query),
    type: normalizeFilter(type),
  };
}

export function resourceFilterChanged(
  page: ResourcePage | undefined,
  currentQuery: unknown,
  currentType: unknown,
  nextQuery: unknown,
  nextType: unknown,
): boolean {
  const q = normalizeFilter(nextQuery);
  const t = normalizeFilter(nextType);
  if (q !== normalizeFilter(currentQuery) || t !== normalizeFilter(currentType)) return true;
  if (!page) return true;
  return normalizeFilter(page.query) !== q || normalizeFilter(page.type) !== t;
}

export function resourceRequestParams(args: {
  page: ResourcePage | undefined;
  append: boolean;
  query: unknown;
  type: unknown;
  subscriptionUid?: string;
  limit?: number;
}): URLSearchParams | null {
  const q = normalizeFilter(args.query).trim();
  const t = normalizeFilter(args.type).trim();
  const page = args.page;
  if (args.append) {
    if (!page?.hasMore) return null;
    if (normalizeFilter(page.query) !== normalizeFilter(args.query) || normalizeFilter(page.type) !== normalizeFilter(args.type)) return null;
  }
  const limit = args.limit || page?.limit || 25;
  const params = new URLSearchParams();
  if (args.subscriptionUid) params.set("subscription", args.subscriptionUid);
  if (q) params.set("q", q);
  if (t) params.set("type", t);
  params.set("limit", String(limit));
  params.set("summary", "true");
  if (args.append && page) {
    if (page.nextCursor) params.set("cursor", page.nextCursor);
    else params.set("offset", String((page.offset || 0) + (page.limit || limit)));
  }
  return params;
}

export function resourcePageFromResponse(
  out: any,
  options: { previous?: ResourcePage; append: boolean; query: unknown; type: unknown; limit?: number },
): ResourcePage {
  const previous = options.previous || createResourcePage(options.limit || 25, normalizeFilter(options.query), normalizeFilter(options.type));
  const info = out?.page || {};
  const limit = info.limit ?? out?.limit ?? options.limit ?? previous.limit ?? 25;
  const previousOffset = options.append ? (previous.offset || 0) + (previous.limit || limit) : 0;
  return {
    limit,
    offset: info.offset ?? out?.offset ?? previousOffset,
    total: info.total ?? out?.total ?? 0,
    hasMore: !!(info.hasMore ?? out?.hasMore),
    nextCursor: info.nextCursor ?? out?.nextCursor ?? "",
    query: normalizeFilter(options.query),
    type: normalizeFilter(options.type),
  };
}
