export type PageMeta = {
  limit: number;
  offset: number;
  total: number;
  hasMore: boolean;
  nextCursor: string;
};

export function createPageMeta(limit = 10, extra: Record<string, any> = {}): PageMeta {
  return { limit, offset: 0, total: 0, hasMore: false, nextCursor: "", ...extra };
}

export function pageRequestParams(page: PageMeta | undefined, append = false): URLSearchParams {
  const limit = page?.limit || 10;
  const params = new URLSearchParams();
  params.set("limit", String(limit));
  if (append) {
    if (page?.nextCursor) params.set("cursor", page.nextCursor);
    else params.set("offset", String((page?.offset || 0) + limit));
  }
  return params;
}

export function updatePageMeta(out: any, previous: PageMeta | undefined, append = false, fallbackLimit = 10): PageMeta {
  const prev = previous || createPageMeta(fallbackLimit);
  const prevLimit = prev.limit || fallbackLimit;
  const previousOffset = append ? (prev.offset || 0) + prevLimit : 0;
  const info = out?.page || {};
  const nextCursor = info.nextCursor ?? out?.nextCursor ?? "";
  return {
    ...prev,
    limit: info.limit ?? out?.limit ?? prevLimit,
    offset: info.offset ?? out?.offset ?? previousOffset,
    total: info.total ?? out?.total ?? (append ? (prev.total ?? 0) : (out?.items?.length ?? 0)),
    hasMore: !!(info.hasMore ?? out?.hasMore),
    nextCursor: nextCursor || "",
  };
}
