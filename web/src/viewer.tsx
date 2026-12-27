import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, useData, base, Picture, post, type Photo, type Pick as SelectPhoto } from './api';
import { galleryPath } from './navigation';
type Detail = Photo & {
  notes: {
    source: string;
    text: string;
  }[];
  locations: Pick<Photo, 'path' | 'size' | 'public' | 'description' | 'alt'>[];
  place?: string;
  place_source?: string;
  place_lat?: number;
  place_lon?: number;
  faces: {
    id: number;
    name: string;
    box: string;
    confirmed: number;
  }[];
};
// Copy the actual decoded grid image (including a tiny preview during a
// fast scroll). Direct links and offscreen photos fall back to the thumb URL.
function GridBase({id}: {id:number}) {
  const ref=useRef<HTMLCanvasElement>(null)
  const [missing,setMissing]=useState(false)
  useLayoutEffect(()=>{
    const canvas=ref.current!
    const ctx=canvas.getContext('2d')
    const images=document.querySelectorAll<HTMLImageElement>('.frame[data-photo="'+id+'"] img')
    const image=Array.from(images).reverse().find(i=>i.complete&&i.naturalWidth>0)
    if(!ctx||!image){setMissing(true);return}
    canvas.width=image.naturalWidth
    canvas.height=image.naturalHeight
    ctx.drawImage(image,0,0)
  },[id])
  return <div className="photo-base">{missing?<Picture id={id}/>:<canvas ref={ref}/>}</div>
}

type Size={width:number,height:number}
// Keep the seven preview elements keyed by asset, so stepping into a
// prefetched photo reuses the already decoded image node.
function Photograph({id, photo, zoom, active}: {id:number,photo?:Detail,zoom:boolean,active:boolean}) {
  const [preview,setPreview]=useState<Size>()
  const [full,setFull]=useState<Size>()
  const filename=photo?.locations[0]?.path??''
  const original=zoom&&/\.(?:jpe?g|png|gif|webp)$/i.test(filename)
  const [warm,setWarm]=useState(false)
  useEffect(()=>{
    if(!active&&preview)setWarm(true)
  },[active,preview])
  return <div hidden={!active} className="photo-surface" style={zoom?full??preview:undefined}>
    {active&&!warm&&<GridBase id={id}/>}
    <Picture key="preview" id={id} large detail prefetch={!active} onDecoded={setPreview}/>
    {original&&<Picture key="original" id={id} large detail original onDecoded={setFull}/>}
  </div>
}

type Neighbor={id:number,idx:number}

function GalleryLink({href, open, children}: {href: string, open: () => void, children: string}) {
  return <a href={href} onClick={e => {
    if (e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    open();
  }}>{children}</a>;
}

type Navigation = {
  openFolder: (folder: string) => void;
  openPlace: (place: string) => void;
  openMap: (lat: number, lon: number) => void;
};

function Location({photo, openPlace, openMap}: Pick<Navigation, 'openPlace' | 'openMap'> & {photo: Detail}) {
  const {place, place_source, place_lat, place_lon} = photo;
  const gps = photo.lat != null && photo.lon != null;
  const lat = gps ? photo.lat : place_lat;
  const lon = gps ? photo.lon : place_lon;
  const inferred = place_source === 'inferred';
  return <section className="photo-location">
    <h4>Location</h4>
    {place && <strong>{place}</strong>}
    {inferred && <small>Estimated from daily location history</small>}
    {gps && <small>GPS · {photo.lat.toFixed(5)}, {photo.lon.toFixed(5)}</small>}
    {!place && !gps && <small>No location available</small>}
    <div className="photo-links">
      {place && <GalleryLink href={galleryPath('Timeline', new URLSearchParams({place, screenshot:'all'}))}
        open={() => openPlace(place)}>All photos here</GalleryLink>}
      {lat != null && lon != null && <GalleryLink href={galleryPath('Map', new URLSearchParams({lat:String(lat), lon:String(lon)}))}
        open={() => openMap(lat, lon)}>Show on map</GalleryLink>}
    </div>
  </section>;
}

export function Viewer({
  idle=false,
  id,
  query,
  close,
  pick,
  index,
  openFolder,
  openPlace,
  openMap
}: Navigation & {
  idle?:boolean;
  id: number;
  query: string;
  close: () => void;
  pick: SelectPhoto;
  index?: number;
}) {
  const [zoom, setZoom] = useState(false),
    [info, toggle] = useState(true);
  const params=new URLSearchParams(query)
  params.set('around',String(id))
  if(index!==undefined)params.set('offset',String(index))
  const {data:nearby}=useQuery<Neighbor[]>({
    queryKey:['neighbors',query,id,index],
    queryFn:({signal})=>api<Neighbor[]>('photos?'+params,undefined,signal),
    placeholderData:(previous,previousQuery)=>previousQuery?.queryKey[1]===query&&previous?.some(p=>p.id===id)?previous:undefined
  })
  const focus=nearby?.find(p=>p.id===id&&p.idx===index)??nearby?.find(p=>p.id===id)
  const adjacent=(delta:number)=>focus&&nearby?.find(p=>p.idx===focus.idx+delta)
  function go(delta:number){
    const target=adjacent(delta)
    if(target){setZoom(false);pick(target.id,target.idx)}
  }
  const ids=new Set([id])
  if(!idle)for(const delta of [1,-1,2,-2,3,-3]){
    const target=adjacent(delta)
    if(target)ids.add(target.id)
  }
  const path = 'photos/' + id;
  const {data: p, error} = useData<Detail>(path);
  const raw = useData<Record<string, unknown>>(path + '/exif', info);
  const [similar, loadSimilar] = useState(false);
  const related = useData<{
    id: number;
  }[]>('similar?id=' + id, info && similar);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
      if (e.target instanceof HTMLTextAreaElement) return;
      if (e.key === 'ArrowRight') go(1);
      if (e.key === 'ArrowLeft') go(-1);
      if (e.key === 'i') toggle(x => !x);
    };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  });
  const f = p?.locations[0];
  return <div className="viewer" role="dialog" aria-label="Photograph">
 <div className="stage">
 <div className="viewbar"><button onClick={close}>✕</button><span>{f?.path.split('/').pop()}</span><button onClick={() => setZoom(!zoom)}>{zoom ? 'Fit' : 'Zoom'}</button><button onClick={() => toggle(!info)}>Info</button></div>
 <div onClick={() => setZoom(!zoom)} className={'print ' + (zoom ? 'zoom' : '')}>
   {error && !p ? <p role="alert">Could not load photograph.</p> : Array.from(ids,asset=>
     <Photograph key={asset} id={asset} active={asset===id} photo={asset===id?p:undefined} zoom={asset===id&&zoom}/>)}
 </div>
 {adjacent(-1)&&<button aria-label="Previous photo" className="prev" onClick={()=>go(-1)}>‹</button>}
 {adjacent(1)&&<button aria-label="Next photo" className="next" onClick={()=>go(1)}>›</button>}
 </div>
 {info && p && <aside key={id}><h3>{f?.description || f?.alt || f?.path.split('/').pop()}</h3>
 <p>{p.taken?.replace('T', ' ') ?? 'Undated'}{p.source==='filename'&&<small> · Estimated from filename</small>}</p>
 {p.screenshot===1&&<p>Screenshot</p>}
 <h4>Equipment</h4><strong>{p.camera || 'Unknown camera'}</strong><p>{p.lens}</p>
 <div className="specs">{[p.focal && p.focal + ' mm', p.aperture && 'ƒ/' + p.aperture, p.shutter && (p.shutter >= 1 ? p.shutter : '1/' + Math.round(1 / p.shutter)) + ' s', p.iso && 'ISO ' + p.iso].filter(Boolean).join('  ·  ')}</div>
 <p>{p.width} × {p.height} · {((f?.size || 0) / 1e6).toFixed(1)} MB</p>
 <Location photo={p} openPlace={openPlace} openMap={openMap} />
 <h4>Files</h4>{p.locations.map(l => {
   const folder = l.path.split('/').slice(0, -1).join('/');
   return <p className="photo-file" key={l.path}>
     <span>{l.public === 1 ? 'Public · ' : ''}{l.path}</span>
     <GalleryLink href={galleryPath('Folders', new URLSearchParams({folder}))}
       open={() => openFolder(folder)}>Open folder</GalleryLink>
   </p>;
 })}
 <a href={base + path + '/original'} download>Download original ↗</a>
 <h4>Local notes & tags</h4>
 {p.notes.filter(n => n.source !== 'manual').map(n => <p key={n.source}>{n.source} · {n.text}</p>)}
 <textarea defaultValue={p.notes.find(n => n.source === 'manual')?.text} placeholder="Add a searchable note…" onBlur={e => {
        if (e.target.value !== e.target.defaultValue) post('annotations', {
          id,
          text: e.target.value
        });
      }} />
 {p.faces.length > 0 && <h4>Faces</h4>}
 {p.faces.map(face => {
        const [x, y, w, h] = (JSON.parse(face.box) as number[]);
        const side = Math.max(w, h * p.height / p.width, .03) * 1.5;
        return <button className="face" key={face.id} onClick={() => {
          const name = prompt('Person name', face.name);
          if (name !== null) post('faces/name', {
            id: face.id,
            name
          });
        }}>
 <span><img src={base + path + '/thumb'} style={{
              width: 100 / side + '%',
              left: (.5 - (x + w / 2) / side) * 100 + '%',
              top: (.5 - (y + h / 2) * p.height / p.width / side) * 100 + '%'
            }} alt="" /></span>
 {face.name || 'Name face'}{face.name && !face.confirmed ? ' · Suggested' : ''}</button>;
      })}
 <button onClick={() => loadSimilar(!similar)}>Similar photos</button>
 {similar && related.data?.length === 0 && <p>No image embeddings available.</p>}
 {similar && !!related.data?.length && <div><h4>Similar photographs</h4>{related.data.slice(0, 6).map(x => <button key={x.id} onClick={() => {setZoom(false);pick(x.id)}}><Picture id={x.id} /></button>)}</div>}
 <details><summary>All metadata</summary><pre>{JSON.stringify(raw.data, null, 2)}</pre></details>
 </aside>}</div>;
}
