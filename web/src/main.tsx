import {People} from './people'
import {DeviceSettings,Connection} from './pwa'
import React, { useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClientProvider } from '@tanstack/react-query';
import Markdown from 'react-markdown';
import { api, base, client, Picture, post, useData, type Album, type Pick, type Status } from './api';
import { Atlas } from './map';
import { Grid, Overview, timelineWheel } from './timeline';
import { timelineFilters, modes, periodTitle, type Mode, type Period } from './dates';
import {SelectionProvider} from './selection'
import {Review} from './review'
import { Viewer } from './viewer';
import {DisplaySettings,Zoom,useDisplay,type Display} from './display'
import {clearPositions,galleryPath,pages,personFilters,readRoute} from './navigation'
import {usePosition} from './position'

function locationRoute(){
  return readRoute(location.pathname+location.search)
}
history.scrollRestoration='manual'
const icons = ['M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z', 'M3 7h4l2-3h6l2 3h4v13H3z M12 10a3.5 3.5 0 1 0 .1 0', 'M3 5h12v14H3z M15 10l6-4v12l-6-4z','M2 5h8l2 3h10v12H2z', 'M12 2a10 10 0 1 0 .1 0 M2 12h20 M12 2q-9 10 0 20q9-10 0-20', 'M3 9V4h5m8 0h5v5m0 6v5h-5m-8 0H3v-5M7 8h10v8H7z', 'M3 5l6-3 6 3 6-3v17l-6 3-6-3-6 3z M9 2v17 M15 5v17', 'M5 5h14v14H5z M5 10h14 M10 10v9 M8 2v3 M16 2v3', 'M4 3h16v13H4z M7 20h10', 'M12 3a4 4 0 1 0 .1 0 M4 21q0-13 16 0', 'M3 4h18v16H3z M3 13h5l2 3h4l2-3h5 M12 6v6 M9 9l3 3 3-3','M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7','M3 5h18 M3 12h18 M3 19h18 M7 3v4 M16 10v4 M9 17v4', 'M12 2a10 10 0 1 0 .1 0 M12 8a4 4 0 1 0 .1 0'];
type Facets = Record<string, {
  value: string;
  n: number;
}[]>;
const label = (s: string) => s.split('/').pop()?.replace(/^_/, '') || 'Photos';
const fmt = (n: number) => n.toLocaleString('en-US');
function DayLocation({openPlace,onDay}:{openPlace:(place:string)=>void,onDay:(date:string)=>void}){
  const [day,setDay]=useState('')
  const result=useData<{place?:string,observed?:string}>('places/day?date='+day,!!day)
  const place=result.data?.place
  return <div className="tools day-location">
    <label>Where was I? <input type="date" value={day} onChange={e=>setDay(e.target.value)}/></label>
    {day&&<>
      {place?<><button onClick={()=>openPlace(place)}>{place}</button>
       <small>Last GPS observation · {result.data?.observed?.slice(0,10)}</small></>:
       <small>{result.error?'Location unavailable':result.isLoading?'Looking up…':'No earlier GPS observation'}</small>}
      <button onClick={()=>onDay(day)}>Photos from this day</button>
    </>}
  </div>
}
function Tasks({
  state: s
}: {
  state: Status;
}) {
  const sizes=useData<{width:number;height:number;views:number}[]>('viewports')
  return <><div className="tools"><button onClick={() => post('index/rescan')}>Rescan library</button><button className="primary" onClick={() => post('jobs/' + (s.paused ? 'resume' : 'pause'))}>{s.paused ? 'Resume' : 'Pause'} workers</button><button onClick={() => post('jobs/retry')}>Retry failures</button></div>
 <p>{s.idle?'Idle':'Active'} · {s.resize} resizing · River · {s.queues.filter(x => x.status === "running").reduce((n, x) => n + x.n, 0)} of {s.workers} workers busy</p>
 {s.gpu_counts && <p>Since startup · {fmt(s.gpu_counts.completed)} GPU resizes · {fmt(s.gpu_counts.busy)} sent to CPU while GPU busy · {fmt(s.gpu_counts.skipped)} bypassed · {fmt(s.gpu_counts.failed)} GPU failures</p>}
 {s.gpu_counts?.run_ms !== undefined && <p>GPU · {s.gpu_counts.active} in flight · {s.gpu_counts.peak} peak · {fmt(s.gpu_counts.buffer_mb)} MB of buffers<br/>
 <small>Average per GPU resize · {s.gpu_counts.prepare_ms.toFixed(1)} ms pixel conversion · {s.gpu_counts.run_ms.toFixed(1)} ms transfers and resize</small></p>}
 {!!sizes.data?.length&&<p>Viewer sizes · {sizes.data.slice(0,5).map(v=>v.width+' × '+v.height+' ('+v.views+' views)').join(' · ')}</p>}
 <p>{s.scanning ? 'Discovering photographs…' : 'Last scan · ' + (s.last || 'Starting')}</p>
 {Array.from(new Set(s.queues.map(x => x.kind))).map(kind => {
      const group = s.queues.filter(x => x.kind === kind),
        n = (key: string) => group.find(x => x.status === key)?.n || 0;
      const done = n('done'),
        total = group.reduce((sum, x) => sum + x.n, 0),
        rate = group.find(x => x.status === 'done')?.recent || 0;
      return <div className="job" key={kind}><div><strong>{kind}</strong> {fmt(done)} / {fmt(total)}</div><progress value={done} max={total} />
 <small>{n('running')} running · {n('queued')} queued · {n('failed')} failed · {n('cancelled')} cancelled {rate > 0 ? ' · ' + rate + '/min · ~' + Math.ceil(n('queued') / rate) + ' min left' : ''}</small>
 <div><button onClick={() => post('jobs/cancel', {
            kind
          })}>Cancel</button><button onClick={() => {
            if (confirm('Reprocess all ' + kind + ' jobs?')) post('jobs/reprocess', {
              kind
            });
          }}>Reprocess</button></div></div>;
    })}
 {s.failed.map(f => <p key={f.kind + f.target}>{f.kind} · {f.path || f.target} · {f.error} <button onClick={() => post('jobs/retry', f)}>Retry</button></p>)}</>;
}
function App() {
  const [initial,init]=useState<Display>()
  const [error,fail]=useState(false)
  useEffect(()=>{api<Display>('display').then(init).catch(()=>fail(true))},[])
  if(error)return <p>Could not load preferences. <button onClick={()=>location.reload()}>Retry</button></p>
  return initial?<Gallery initial={initial}/>:null
}
function Gallery({initial}:{initial:Display}){
  const [entry]=useState(locationRoute)
  const {display,change:configure,error:saveError}=useDisplay(entry.focus?{...initial,mode:'All Photos'}:initial)
  const {mode,zoom,direction}=display
  const [url, setURL] = useState(entry.path),
    [expanded, expand] = useState(false)
  const [jump,setJump]=useState<string|number|undefined>(entry.focus)
  const [status, setStatus] = useState<Status>(),
    [view, show] = useState<{
      id: number;
      index?: number;
    }|undefined>(()=>{
      const id=entry.photo
      return id?{id,index:history.state?.index}:undefined
    });
  const [controls,setControls]=useState(false)
  const [mobile,setMobile]=useState(()=>matchMedia('(max-width:880px)').matches)
  useEffect(()=>{
   const media=matchMedia('(max-width:880px)')
   const resize=()=>setMobile(media.matches)
   media.addEventListener('change',resize)
   return ()=>media.removeEventListener('change',resize)
  },[])
  const main = useRef<HTMLElement>(null);
  const {params,page}=readRoute(url)
  React.useLayoutEffect(()=>{
    const canonical=galleryPath(page,params,view?.id)
    if(canonical!==location.pathname+location.search)history.replaceState(history.state,'',canonical)
  },[])
  const hideByDefault=page==='Timeline'&&!params.has('folder')&&display.hideScreenshots
  const dir = params.get('folder'),
    filtersQuery = params.toString(),
    isFolder = dir !== null && page !== 'Map';
  const browse = ['Timeline','Cameras','Public','Screenshots','Videos','Folders','Map'].includes(page)
  const chronological=(page==='Timeline'||page==='Cameras'||page==='Public'||page==='Screenshots'||page==='Videos')&&!isFolder
  useEffect(()=>{
    if(chronological&&mode==='All Photos'&&!view&&display.scrollSpeed>1)
      return timelineWheel(main.current!,display.scrollSpeed)
  },[chronological,mode,view,url,display.scrollSpeed])
  const sorted=timelineFilters(page,params,display.hideScreenshots)
  const scopedQuery=sorted.toString()
  if(chronological)sorted.set('sort',direction)
  if(page==='Timeline')sorted.set('inbox','1')
  const query=sorted.toString()
  const timeline=useData<Period[]>('timeline?'+query,chronological)
  const facets = useData<Facets>('facets?' + query, browse && (!chronological || expanded) || page === 'Equipment');
  const total=chronological?timeline.data?.reduce((n,s)=>n+s.n,0)??0:facets.data?.total[0]?.n||0;
  const albums = useData<Album[]>('folders', isFolder || page === 'Collections');
  const album = albums.data?.find(a => a.path === dir);
  const saved = useData<{
    name: string;
    query: string;
  }[]>('saved', page === 'Collections');
  const people = useData<{
    name: string;
    id: number;
    n: number;
  }[]>('people', page === 'People');
  const ready=chronological?!!timeline.data:isFolder?!!albums.data&&!!facets.data:
    page==='People'?!!people.data:page==='Collections'?!!albums.data&&!!saved.data:
    page==='Equipment'?!!facets.data:page==='Tasks'||page==='Settings'?!!status:true
  usePosition(main,JSON.stringify([url,chronological?mode:null,chronological?query:null]),
    ready,jump)
  const [term, input] = useState(params.get('q') || '');
  function navigate(next: string, filters = new URLSearchParams()) {
    if (next === 'Timeline' && filters.has('folder')) next = 'Folders';
    if (next === 'Folders' && !filters.has('folder')) filters.set('folder', '');
    if (next === 'Public') filters.set('public', 'true');
    if(next!==page)setControls(false)
    const path=galleryPath(next,filters)
    history.pushState({},'',path)
    setURL(path)
    setJump(undefined)
    show(undefined);
  }
  function change(key: string, val: string, next = page) {
    const copy = new URLSearchParams(filtersQuery);
    if (val) copy.set(key, val);else copy.delete(key);
    navigate(next, copy);
  }
  function openFolder(path: string) {
    navigate('Folders', new URLSearchParams({
      folder: path
    }));
  }
  function openTimeline(href:string){
    const target=readRoute(href)
    navigate('Timeline',target.params)
    input('')
    expand(false)
    setControls(false)
    if(mode!=='All Photos')configure({mode:'All Photos'})
    setJump(target.focus)
  }
  function openPerson(person:string|number){
    navigate('Timeline',personFilters(person))
    input('')
    expand(false)
    if(mode!=='All Photos')configure({mode:'All Photos'})
  }
  function openPlace(place:string){
    navigate('Timeline',new URLSearchParams({place,screenshot:'all'}))
  }
  function openMap(lat:number,lon:number){
    navigate('Map',new URLSearchParams({lat:String(lat),lon:String(lon)}))
  }
  const pick=React.useCallback<Pick>((id,index)=>{
    setControls(false)
    const route=locationRoute()
    const path=galleryPath(route.page,route.params,id)
    if(route.photo)history.replaceState({...history.state,index},'',path)
    else history.pushState({viewer:true,index},'',path)
    show({id,index})
  },[])
  function closeViewer(){
    if(history.state?.viewer)history.back()
    else{
      history.replaceState({},'',url)
      show(undefined)
    }
  }
  useEffect(() => {
    const back = () => {
      const route=locationRoute()
      setURL(route.path)
      setJump(undefined)
      show(route.photo?{id:route.photo,index:history.state?.index}:undefined)
    };
    window.addEventListener('popstate', back);
    const stream = new EventSource(base + 'events');
    // Reading cached photographs may generate no network requests. Wake the
    // service on input, without letting a forgotten tab act as a heartbeat.
    let updated=0,lastInput=Date.now(),idle=false,inboxVersion:string|undefined
    function activity(){
      const now=Date.now()
      if(document.hidden||now-lastInput<15000)return
      lastInput=now
      void fetch(base+'activity',{method:'POST'}).then(r=>{
        if(r.status===401)location.reload()
      }).catch(()=>{})
    }
    const inputs=['pointerdown','pointermove','keydown','wheel','touchstart','focus']
    for(const name of inputs)window.addEventListener(name,activity,{passive:true})
    document.addEventListener('visibilitychange',activity)
    stream.onmessage = e => {
      const s: Status = JSON.parse(e.data);
      setStatus(s);
      if(inboxVersion!==undefined&&s.inboxVersion!==inboxVersion){
        void client.invalidateQueries({predicate:q=>String(q.queryKey[0]).includes('inbox=1')||q.queryKey[0]==='neighbors'||q.queryKey[0]==='review?view=inbox'})
      }
      inboxVersion=s.inboxVersion
      if(s.idle){
        idle=true
        lastInput=0
        client.removeQueries({type:'inactive',fetchStatus:'idle'})
        return
      }
      if (idle || (!document.hidden && Date.now()-lastInput<30000 && Date.now() - updated > 12000 && (s.scanning || s.queues.some(j => j.kind!=='tiny' && j.kind!=='preview' && j.recent > 0)))) {
        idle=false
        updated = Date.now();
        client.invalidateQueries();
      }
    };
    return () => {
      stream.close();
      for(const name of inputs)window.removeEventListener(name,activity)
      document.removeEventListener('visibilitychange',activity)
      window.removeEventListener('popstate', back);
    };
  }, []);
  useEffect(() => {
    input(params.get('q') || '');
  }, [url]);
  const pending = status?.queues.filter(x => ['queued', 'running'].includes(x.status)).reduce((n, x) => n + x.n, 0);
  const children = albums.data?.filter(a => a.parent === dir && a.path !== dir) || [];
  const ordered = (embed: boolean) => {
    const order = (embed ? album?.meta.embedded_order : album?.meta.subalbum_order) || [];
    const rank = (a: Album) => {
      const n = order.indexOf(a.path.split('/').pop()!);
      return n < 0 ? Infinity : n;
    };
    return children.filter(a => a.path.split('/').pop()!.startsWith('_') === embed).sort((a, b) => rank(a) - rank(b) || (embed ? 1 : -1) * (a.latest || '').localeCompare(b.latest || ''));
  };
  const card = (a: Album) => <button className="album" key={a.path} onClick={() => openFolder(a.path)}>{a.cover && <Picture id={a.cover} />}<strong>{label(a.path)} {a.secret ? ' · Secret' : ''}</strong><small>{a.meta.collect ? 'Smart collection' : fmt(a.count) + ' photos'}</small></button>;
  const select = (key: string, title: string) => <select aria-label={title} key={key} value={params.get(key) || ''} onChange={e => change(key, e.target.value)}><option value="">{key==='camera'?(page==='Cameras'?'Any camera':'All devices'):title}</option>
   {key==='camera'&&page!=='Cameras'&&<option value="any">Any camera</option>}{facets.data?.[key]?.filter(x => x.value).map(x => <option key={x.value} value={x.value}>{x.value} ({fmt(x.n)})</option>)}</select>;
  function switchMode(next:Mode,target?:string){
    main.current?.scrollTo(0,0)
    setJump(target)
    configure({mode:next})
  }
  const filters=Array.from(params.entries()).filter(([k])=>k!=='folder'&&k!=='sort'&&k!=='lat'&&k!=='lon'&&!(page==='Screenshots'&&k==='screenshot')&&!(page==='Public'&&k==='public'))
  return <SelectionProvider scope={url}>
  {browse&&page!=='Map'&&<button className="mobile-menu" aria-label={controls?'Hide gallery controls':'Show gallery controls'} aria-expanded={controls} onClick={()=>{if(controls)expand(false);setControls(!controls)}}>
   <svg viewBox="0 0 24 24" aria-hidden="true"><path d={controls?'M6 6l12 12M6 18L18 6':'M4 6h16M4 12h16M4 18h16'}/></svg>
  </button>}
  <nav aria-label="Gallery">
   <div className="brand"><i aria-hidden="true"/>Piktjure</div>
   <small>Library</small>
   {pages.map((p,i)=><React.Fragment key={p}>
    {p==='Tasks'&&<small>System</small>}
    <button onClick={()=>navigate(p)} aria-current={p===page?'page':undefined} className={p===page?'active':''}>
     <svg viewBox="0 0 24 24"><path d={icons[i]}/></svg>{p==='Timeline'?'Photos':p==='Cameras'?'Camera Photos':p}
    </button>
   </React.Fragment>)}
   <button className="sync" onClick={()=>navigate('Tasks')}><i/>{!status?'Connecting':status.paused?'Paused':status.scanning?'Scanning…':pending?fmt(pending)+' jobs':'Up to date'}</button>
  </nav>
  <main ref={main} className={chronological?'roll':undefined}>
   <header>
    <div className="toolbar-start">
      {(!chronological||mode==='All Photos')&&browse&&page!=='Map'?
       <Zoom zoom={zoom} change={configure}/>:<h1>{page==='Timeline'?'Photos':page}</h1>}
      {chronological&&<label className="jump" title="Jump to month">
       <svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="16" rx="3"/><path d="M7 3v4m10-4v4M3 10h18M8 14h2m4 0h2m-8 3h2"/></svg>
       <select aria-label="Jump to month" value="" onChange={e=>switchMode('All Photos',e.target.value)}>
        <option value="" disabled>Jump to month</option>
        {timeline.data?.some(s=>!s.period)&&<option value="undated">Undated</option>}
        {timeline.data?.filter(s=>s.period).map(s=><option key={s.period} value={s.period!}>{periodTitle(s.period)}</option>)}
       </select>
      </label>}
      {chronological&&<button className="direction" title={direction==='newest'?'Newest first · switch to oldest first':'Oldest first · switch to newest first'} aria-label="Oldest first" aria-pressed={direction==='oldest'} onClick={()=>{
       main.current?.scrollTo(0,0)
       setJump(undefined)
       configure({direction:direction==='newest'?'oldest':'newest'})
      }}><svg viewBox="0 0 24 24"><path d="M5 4v16m-3-3 3 3 3-3"/><path d={direction==='newest'?'M10 5h12M10 12h8M10 19h4':'M10 5h4M10 12h8M10 19h12'}/></svg></button>}
    </div>
    {chronological&&<div className="segments" role="group" aria-label="Timeline view">
      {modes.map(m=><button key={m} aria-pressed={mode===m} onClick={()=>switchMode(m)}>{m}</button>)}
    </div>}
    {browse&&<div className="toolbar-end">
      <button className={'filter-toggle '+(expanded||filters.length?'active':'')} aria-expanded={expanded} onClick={()=>expand(!expanded)}>
       <svg viewBox="0 0 24 24"><path d="M3 7h3m5 0h10M3 17h10m5 0h3"/><circle cx="8.5" cy="7" r="2.5"/><circle cx="15.5" cy="17" r="2.5"/></svg>Filters
      </button>
      <form className="search" onSubmit={e=>{e.preventDefault();change('q',term)}}>
       <svg viewBox="0 0 24 24"><circle cx="10" cy="10" r="6.8"/><path d="m15 15 6 6"/></svg>
       <input aria-label="Search photos" type="search" placeholder="Search" value={term} onChange={e=>{input(e.target.value);if(!e.target.value&&params.has('q'))change('q','')}}/>
      </form>
    </div>}
   </header>
   {saveError&&<p role="alert">Could not save preferences. <button onClick={()=>configure({})}>Retry</button></p>}
   {(page==='Processing'||page==='Trash')&&<Review key={url} trash={page==='Trash'} start={page==='Processing'?params.get('item')??undefined:undefined}/>}
   {page==='Settings'&&<><DisplaySettings display={display} change={configure}/><DeviceSettings/><form method="post" action="/logout" onSubmit={clearPositions}><button type="submit">Sign out</button></form></>}
   {isFolder&&<div className="crumb"><button onClick={()=>openFolder('')}>Folders</button>{dir&&dir.split('/').map((d,i)=><button key={i} onClick={()=>openFolder(dir.split('/').slice(0,i+1).join('/'))}> / {d}</button>)}</div>}
   {browse&&<>
   {expanded&&<div className="tools filter-options">{select('year','All years')}{select('camera','Camera')}{select('lens','Lens')}
    {page!=='Map'&&<button onClick={()=>navigate('Map',new URLSearchParams(scopedQuery))}>On map</button>}
    <button onClick={()=>{const name=prompt('Collection name');if(name)post('saved',{name,query:params.get('screenshot')==='all'?filtersQuery:scopedQuery})}}>Save search</button>
    {!!filters.length&&<button onClick={()=>isFolder?openFolder(dir!):navigate(page)}>Reset</button>}
   </div>}
 {expanded&&<DayLocation openPlace={openPlace} onDay={day=>navigate('Timeline',new URLSearchParams({from:day,to:day,screenshot:'all'}))}/>}
 {expanded && <form className="tools more" key={query} onSubmit={e => {
          e.preventDefault();
          const p = new URLSearchParams(filtersQuery);
          new FormData(e.currentTarget).forEach((v, k) => v ? p.set(k, k === 'month' ? String(v).padStart(2, '0') : String(v)) : p.delete(k));
          navigate(page, p);
        }}>
 {Object.entries({
            from: 'From',
            to: 'To',
            month: 'Month',
            minIso: 'Min ISO',
            maxIso: 'Max ISO',
            aperture: 'Aperture',
            focal: 'Focal mm',
            shutter: 'Shutter s'
          }).map(([k, title]) => <label key={k}>{title}<input type={k === 'from' || k === 'to' ? 'date' : 'number'} step={k === 'month' ? 1 : 'any'} name={k} defaultValue={params.get(k) || ''} /></label>)}
 {select('category', 'Orientation')}
 {page!=='Screenshots'&&<select aria-label="Screenshot filter" name="screenshot" defaultValue={params.get('screenshot')||''}><option value="">{hideByDefault?'Hide screenshots (default)':'All images'}</option>
 {hideByDefault&&<option value="all">All images</option>}<option value="1">Screenshots only</option>{(!hideByDefault||params.get('screenshot')==='0')&&<option value="0">Hide screenshots</option>}</select>}<select name="gps" defaultValue={params.get('gps') || ''}><option value="">All locations</option><option value="1">GPS</option><option value="0">No GPS</option></select><button className="primary">Apply</button></form>}
 <div className="chips">{filters.map(([k, v]) => <button key={k} onClick={() => change(k, '', k === 'public' ? 'Timeline' : page)}>{k==='camera'&&v==='any'?'Any camera':k === 'screenshot' ? (v==='1'?'Screenshots only':v==='all'?'All images':'Hide screenshots') : k==='face'?'Likely face matches':k === 'bbox' ? 'Map area' : k + ' · ' + v} ×</button>)}</div></>}
 {chronological&&params.has('face')&&total===1&&<p role="status">Only one photo matched this face.</p>}
 {facets.error&&<p>{facets.error.message}</p>}{timeline.error&&<p>{timeline.error.message}</p>}
 {album?.info && <article><Markdown components={{
          img: () => null,
          a: ({
            href,
            children
          }) => <button onClick={() => href?.startsWith('/') && openFolder('public/' + decodeURI(href).replace(/^\/|\/$/g, ''))}>{children}</button>
        }}>{album.info}</Markdown></article>}
 {isFolder && <div className="cards">{ordered(false).map(card)}</div>}
 {page === 'Map' ? <Atlas query={query} pick={pick} filter={box => change('bbox', box, 'Timeline')} /> : browse && <>{chronological&&mode!=='All Photos'?
   <Overview mode={mode} periods={timeline.data??[]} open={p=>switchMode('All Photos',p)}/>:
   (!chronological||timeline.data)&&<Grid key={query} query={query} total={total} pick={pick} zoom={zoom} onZoom={zoom=>configure({zoom})}
    packed={chronological&&mobile&&!controls} periods={chronological?timeline.data:undefined} jump={jump} onJump={()=>setJump(undefined)}/>}
   {chronological&&total>0&&<footer>{fmt(total)} {total===1?'photo':'photos'}</footer>}
 {isFolder && ordered(true).map(a => <section key={a.path}><h2><button onClick={() => openFolder(a.path)}>{label(a.path)} ↗</button></h2><Grid query={'folder=' + encodeURIComponent(a.path)} total={a.count} pick={id => pick(id)} zoom={zoom} onZoom={zoom=>configure({zoom})} /></section>)}
 {!timeline.isLoading && !facets.isLoading && !total && !children.length && <p>{pending ? 'Indexing the library…' : 'No matching photographs.'}</p>}</>}
 {page === 'Collections' && <><h2>Saved searches</h2>{saved.data?.length === 0 && <p>Use Save search in the gallery to create a collection.</p>}{saved.data?.map(x => <div key={x.name} className="line"><button onClick={() => navigate('Timeline', new URLSearchParams(x.query))}>{x.name}</button><button onClick={() => post('saved', {
            name: x.name,
            delete: true
          })}>Remove</button></div>)}<h2>Tintinburgh</h2><div className="cards">{albums.data?.filter(a => !!a.meta.collect).map(card)}</div></>}
 {page === 'Equipment' && <div className="columns">{['camera', 'lens'].map(k => <section key={k}><h2>{k === 'camera' ? 'Cameras' : 'Lenses'}</h2>{k==='camera'&&<button className="line" onClick={()=>navigate('Cameras')}>Any camera<span>Exclude phones</span></button>}{facets.data?.[k].filter(x => x.value).map(x => <button className="line" key={x.value} onClick={() => change(k, x.value, 'Timeline')}>{x.value}<span>{fmt(x.n)}</span></button>)}</section>)}</div>}
 {page === 'People' && (people.error?<p role="alert">{people.error.message}</p>:people.data&&<People people={people.data} open={openPerson} view={id=>pick(id)}/>)}
 {status && page === 'Tasks' && <Tasks state={status} />}
 {status && page === 'Settings' && <section><h2>Local storage</h2>{['root', 'data', 'cache', 'workers'].map(k => <div className="line" key={k}><strong>{k}</strong>{String(status[(k as keyof Status)])}</div>)}<p>Change paths and worker limits with the server startup flags. Only review actions can move or delete photos.</p></section>}
 </main>{view && <Viewer openProcessing={item=>navigate('Processing',new URLSearchParams({item}))} openTimeline={openTimeline} openPerson={openPerson} idle={status?.idle} openFolder={openFolder} openPlace={openPlace} openMap={openMap} pick={pick} query={query} index={view.index} id={view.id} close={closeViewer} />}</SelectionProvider>;
}
// Keep a single React root when webpack replaces the application module.
type HotData={root?:ReturnType<typeof createRoot>}
declare global {
  interface ImportMeta {
    webpackHot?:{data?:HotData,accept():void,dispose(fn:(data:HotData)=>void):void}
  }
}
const hot=import.meta.webpackHot
const root=hot?.data?.root ?? createRoot(document.getElementById('root')!)
if(hot){
  hot.accept()
  hot.dispose(data=>{data.root=root})
}
root.render(<QueryClientProvider client={client}><App /><Connection/></QueryClientProvider>);
