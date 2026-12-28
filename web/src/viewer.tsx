import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, useData, base, FullPhoto, Picture, post, type Photo, type Pick as SelectPhoto } from './api';
import {Movie,useViewport,duration} from './video'
import {usePhotoZoom,useSwipe} from './zoom'
import {DeletionMark,InboxControls,imageURL} from './review'
import { allPhotosLink, galleryPath } from './navigation';
type Detail = Photo & {
  stamp:string; state:string;
  notes: {
    source: string;
    text: string;
  }[];
  locations: ({stamp:string;label?:string}&Pick<Photo, 'path' | 'size' | 'public' | 'description' | 'alt'>)[];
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
type SizeStyle={width:string,height:string}
// Keep the seven preview elements keyed by asset, so stepping into a
// prefetched photo reuses the already decoded image node.
function Photograph({id, full, zoom, active,viewport}: {id:number,viewport:string,full:boolean,zoom?:SizeStyle,active:boolean}) {
  const [preview,setPreview]=useState<Size>()
  const [warm,setWarm]=useState(false)
  useEffect(()=>{
    if(!active&&preview)setWarm(true)
  },[active,preview])
  return <div hidden={!active} className="photo-surface" style={zoom}>
    {active&&!warm&&<GridBase id={id}/>}
    <Picture key="preview" id={id} large detail viewport={viewport} prefetch={!active} onDecoded={setPreview}/>
    {full&&<FullPhoto src={base+'photos/'+id+'/original?inline=1'}/>}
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
  openProcessing: (item:string) => void;
  openTimeline: (href:string) => void;
  openPerson: (person: string | number) => void;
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
  openProcessing,
  openTimeline,
  openPerson,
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
  const photoZoom=usePhotoZoom(id)
  const zoom=photoZoom.scale>1
  const [info, toggle] = useState(()=>!matchMedia('(max-width:880px)').matches);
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
    if(target){pick(target.id,target.idx)}
  }
  useSwipe(photoZoom.ref,go)
  const ids=new Set([id])
  if(!idle)for(const delta of [1,-1,2,-2,3,-3]){
    const target=adjacent(delta)
    if(target&&target.id>0)ids.add(target.id)
  }
  const viewport=useViewport(photoZoom.ref,id,ids)
  const path = 'photos/' + id;
  const {data: p, error} = useData<Detail>(path);
  const movie=p?.duration!=null
  const raw = useData<Record<string, unknown>>(path + '/exif', info&&id>0);
  const [similar, loadSimilar] = useState(false);
  const related = useData<{
    id: number;
  }[]>('similar?id=' + id, info && id>0 && similar);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
      if (e.target instanceof HTMLVideoElement||e.target instanceof HTMLTextAreaElement) return;
      if (e.key === 'ArrowRight') go(1);
      if (e.key === 'ArrowLeft') go(-1);
      if (e.key === 'i') toggle(x => !x);
    };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  });
  const timelineLink=allPhotosLink(id,p?.screenshot===1)
  const inbox=id<0
  const processingItem=p?.path+'|'+p?.stamp
  const matches=p?.locations?.filter(l=>l.path.split('/').slice(0,-1).join('/')===params.get('folder'))
  const match=matches?.length===1?matches[0]:undefined
  const f=match??p?.locations?.[0]
  return <div className="viewer" role="dialog" aria-label="Photograph">
 <div className="stage">
 <div className="viewbar"><button aria-label="Close photo" onClick={close}>✕</button><span>{inbox?p?.path:f?.path.split('/').pop()}</span>{p&&inbox?<InboxControls key={id} item={p} close={close}/>:p&&<DeletionMark key={id} asset={id} file={p.locations.length===1?f:match}/>}<button aria-pressed={info} onClick={() => toggle(!info)}>Info</button></div>
 <div ref={photoZoom.ref} className={'print ' + (zoom ? 'zoom' : '')}>
   {movie&&viewport?<Movie key={id} url={inbox&&p?imageURL(p,false)+'&play=1':base+path+'/video?'+viewport} poster={base+path+'/preview'}/>:!viewport?null:error && !p ? <p role="alert">Could not load photograph.</p> : Array.from(ids,asset=>
     <Photograph viewport={viewport} key={asset} id={asset} active={asset===id} full={asset===id&&photoZoom.full} zoom={asset===id?photoZoom.size:undefined}/>)}
 </div>
 {adjacent(-1)&&<button aria-label="Previous photo" className="prev" onClick={()=>go(-1)}>‹</button>}
 {adjacent(1)&&<button aria-label="Next photo" className="next" onClick={()=>go(1)}>›</button>}
 </div>
 {info&&inbox&&p&&<aside key={id}><h3>{p.path}</h3>
 <p>{p.taken?.replace('T',' ')||'Undated'} · Processing</p>
 <p><GalleryLink href={galleryPath('Processing',new URLSearchParams({item:processingItem}))} open={()=>openProcessing(processingItem)}>Open in Processing</GalleryLink></p>
 <p>{p.state==='green'?'Keep':'Unreviewed'}</p>
 <GalleryLink href={timelineLink} open={()=>openTimeline(timelineLink)}>Show in All Photos</GalleryLink>
 </aside>}
 {info && !inbox && p && <aside key={id}><h3>{f?.description || f?.alt || f?.path.split('/').pop()}</h3>
 <p>{p.taken?.replace('T', ' ') ?? 'Undated'}{p.source==='filename'&&<small> · Estimated from filename</small>}</p>
 <GalleryLink href={timelineLink} open={()=>openTimeline(timelineLink)}>Show in All Photos</GalleryLink>
 {p.duration!=null&&<p>Video · {duration(p.duration)} · {p.codec}</p>}
 {p.paired&&<button onClick={()=>pick(p.paired!)}>{movie?'Open paired photo':'Open paired video'}</button>}
 {p.screenshot===1&&<p>Screenshot</p>}
 <h4>Equipment</h4><strong>{p.camera || 'Unknown camera'}</strong><p>{p.lens}</p>
 <div className="specs">{[p.focal && p.focal + ' mm', p.aperture && 'ƒ/' + p.aperture, p.shutter && (p.shutter >= 1 ? p.shutter : '1/' + Math.round(1 / p.shutter)) + ' s', p.iso && 'ISO ' + p.iso].filter(Boolean).join('  ·  ')}</div>
 <p>{p.width} × {p.height} · {((f?.size || 0) / 1e6).toFixed(1)} MB</p>
 <Location photo={p} openPlace={openPlace} openMap={openMap} />
 <h4>Files</h4>{p.locations.map(l => {
   const folder = l.path.split('/').slice(0, -1).join('/');
   return <div className="photo-file" key={l.path}>
     <span>{l.public === 1 ? 'Public · ' : ''}{l.path}</span>
     <GalleryLink href={galleryPath('Folders', new URLSearchParams({folder}))}
       open={() => openFolder(folder)}>Open folder</GalleryLink>
     {p.locations.length>1&&l.label==='red'&&<small>Marked for Trash</small>}
   </div>;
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
        return <div className="face-row" key={face.id}>
          <button className="face" onClick={() => openPerson(face.name || face.id)}
            aria-label={face.name ? 'View photos of ' + face.name : 'Find photos of this person'}>
 <span><img src={base + path + '/thumb'} style={{
              width: 100 / side + '%',
              left: (.5 - (x + w / 2) / side) * 100 + '%',
              top: (.5 - (y + h / 2) * p.height / p.width / side) * 100 + '%'
            }} alt="" /></span>
            {face.name || 'Find this person'}{face.name && !face.confirmed ? ' · Suggested' : ''}
          </button>
          <button className="person-link" onClick={() => {
            const name = prompt('Person name', face.name);
            if (name !== null) post('faces/name', {id: face.id, name});
          }}>{face.name ? 'Rename' : 'Assign'}</button>
        </div>;
      })}
 <button onClick={() => loadSimilar(!similar)}>Similar photos</button>
 {similar && related.data?.length === 0 && <p>No image embeddings available.</p>}
 {similar && !!related.data?.length && <div><h4>Similar photographs</h4>{related.data.slice(0, 6).map(x => <button key={x.id} onClick={() => {pick(x.id)}}><Picture id={x.id} /></button>)}</div>}
 <details><summary>All metadata</summary><pre>{JSON.stringify(raw.data, null, 2)}</pre></details>
 </aside>}</div>;
}
