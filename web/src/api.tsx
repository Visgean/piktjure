import React from 'react';
import { useQuery, QueryClient } from '@tanstack/react-query';
export const base = '/api/v1/';
export const client = new QueryClient({
  defaultOptions: {
    queries: {
      networkMode:'always',
      retry: 1,
      staleTime: 15000,
      refetchOnWindowFocus: false
    }
  }
});
export async function api<T>(url: string, body?: unknown, signal?: AbortSignal, priority: RequestPriority = 'auto'): Promise<T> {
  if(body!==undefined && !navigator.onLine) throw Error('Reconnect to make changes.')
  const res = await fetch(base + url, body === undefined ? {signal, priority} : {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json'
    },
    body: JSON.stringify(body)
  });
  if (res.status===401) location.reload();
  if (!res.ok) throw Error(await res.text());
  return res.json();
}
export function useData<T>(path: string, enabled = true, priority: RequestPriority = 'auto') {
  return useQuery({
    queryKey: [path],
    queryFn: ({signal}) => api<T>(path, undefined, signal, priority),
    enabled
  });
}
export async function post(url: string, body: unknown = {}) {
  try {
    await api(url, body);
    await client.invalidateQueries();
  } catch (e) {
    alert(String(e));
  }
}
export type Photo = {
  duration:number|null; codec:string|null; paired?:number;
  id: number;
  path: string;
  folder: string;
  taken: string | null;
  source: string | null;
  screenshot: number;
  camera: string;
  lens: string;
  width: number;
  height: number;
  iso: number;
  shutter: number;
  aperture: number;
  focal: number;
  lat: number;
  lon: number;
  description: string;
  alt: string;
  public: number;
  size: number;
};
export type Album = {
  path: string;
  parent: string;
  cover: number;
  latest: string;
  info: string;
  secret: number;
  count: number;
  meta: {
    subalbum_order?: string[];
    embedded_order?: string[];
    collect?: unknown;
  };
};
export type Status = {
  inboxVersion?:string;
  queues: {
    kind: string;
    status: string;
    n: number;
    recent: number;
  }[];
  failed: {
    kind: string;
    target: string;
    path: string;
    error: string;
  }[];
  paused: boolean;
  scanning: boolean;
  last: string;
  workers: number;
  max_workers: number;
  idle: boolean;
  resize: string;
  gpu_counts?: {active:number; peak:number; buffer_mb:number; prepare_ms:number; run_ms:number; completed:number; busy:number; skipped:number; failed:number};
  root: string;
  data: string;
  cache: string;
};
export type Pick = (id: number, index?: number) => void;
// Keep the preview visible until the browser has pixels ready to paint.
// A virtualized tile may disappear before decoding finishes.
type Decoded = (size: {width: number, height: number}) => void;
async function revealDetail(event: React.SyntheticEvent<HTMLImageElement>, decoded?: Decoded) {
  const image = event.currentTarget;
  try {
    await image.decode();
  } catch {
    // Some browsers can still display a loaded image after decode rejects.
    if (!image.complete || !image.naturalWidth) return;
  }
  if (!image.isConnected) return;
  image.dataset.ready = "true";
  decoded?.({width: image.naturalWidth, height: image.naturalHeight});
}

export function FullPhoto({src}:{src:string}){
  return <img key={src} className="detail" src={src} alt="" decoding="async" fetchPriority="high"
    onLoad={event=>void revealDetail(event)}/>
}

export function Picture({
  id, viewport,
  large = false, lazy = false, detail = false, prefetch = false, onDecoded
}: {
  id: number; viewport?:string;
  large?: boolean; lazy?: boolean; detail?: boolean; prefetch?: boolean; onDecoded?: Decoded;
}) {
  const [attempt, retry] = React.useState(0);
  const [broken, set] = React.useState(false);
  React.useEffect(() => {
    set(false);
    retry(0);
  }, [id, large]);
  React.useEffect(() => {
    if (!broken || attempt >= 7) return;
    const t = setTimeout(() => {
      retry(x => x + 1);
      set(false);
    }, Math.min(8000, 400 * 2 ** attempt));
    return () => clearTimeout(t);
  }, [broken, attempt]);
  if (broken) return <span className="pending">{attempt >= 7 ? 'Unavailable' : 'Developing…'}</span>;
  const src = base + 'photos/' + id + (large ? '/preview'+(viewport?'?'+viewport:'') : '/thumb');
  return <img key={src} src={src} alt="" loading={lazy ? "lazy" : "eager"}
    className={detail ? "detail" : undefined}
    fetchPriority={prefetch ? "low" : large ? "high" : detail ? "low" : "auto"}
    decoding={detail ? "async" : "auto"}
    onLoad={detail ? event => revealDetail(event, onDecoded) : undefined}
    onError={() => set(true)} />;
}
