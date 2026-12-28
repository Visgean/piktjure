import {createContext,useContext,memo,useMemo,useLayoutEffect, useRef, useState} from 'react'
import {duration} from './video'
import {usePinch} from './zoom'
import {selectFocused,useSelection} from './selection'
import {useQuery} from '@tanstack/react-query'
import {api, base, Picture, useData, type Photo, type Pick as SelectPhoto} from './api'

import {wheelDistance,scrollVelocity,gridWindow,gridPages,gridSize,photoAnchor,photoCenter,anchorTop,compactPages,compactSize,compactZoom,yearBadges,minZoom,maxZoom,layout,anchor,count,months,periodTitle,type Section,type Period,type Mode} from './dates'

import {useMeasuredGrid} from './position'
import {DateRail} from './rail'

// Preserve native touch and keyboard movement. Blend coarse wheel steps over
// a few frames, dropping residual movement immediately on direction changes.
export function timelineWheel(main:HTMLElement,speed:number){
 let remaining=0,frame=0,last=0
 const reduced=matchMedia('(prefers-reduced-motion: reduce)')
 function stop(){
  cancelAnimationFrame(frame)
  frame=remaining=last=0
 }
 function run(now:number){
  const elapsed=last?Math.max(1,now-last):16
  last=now
  const step=Math.abs(remaining)<2?remaining:remaining*(1-Math.exp(-elapsed/36))
  remaining-=step
  main.scrollTop+=step
  if(remaining)frame=requestAnimationFrame(run)
  else stop()
 }
 function wheel(e:WheelEvent){
  const pixels=wheelDistance(e,speed,main.clientHeight)
  if(!pixels||!e.cancelable||e.defaultPrevented||(e.target as Element).closest('input,select,textarea')){stop();return}
  e.preventDefault()
  if(remaining*pixels<0)stop()
  if(reduced.matches||(e.deltaMode===0&&Math.abs(e.deltaY)<45&&!frame)){
   main.scrollTop+=pixels
   return
  }
  remaining+=pixels
  if(!frame)frame=requestAnimationFrame(run)
 }
 main.addEventListener('wheel',wheel,{passive:false})
 main.addEventListener('pointerdown',stop,true)
 main.addEventListener('keydown',stop,true)
 return ()=>{
  stop()
  main.removeEventListener('wheel',wheel)
  main.removeEventListener('pointerdown',stop,true)
  main.removeEventListener('keydown',stop,true)
 }
}

type GridProps = {
 query:string, total:number, pick:SelectPhoto, zoom:number,onZoom:(value:number)=>void,
 packed?:boolean, periods?:Period[], jump?:string|number, onJump?:()=>void
}
export function Grid({query,total,pick,zoom,onZoom,packed=false,periods,jump,onJump}:GridProps){
 const ref=useRef<HTMLDivElement>(null)
 const [size,resize]=useState({width:0,y:0,height:0,bar:0,origin:0})
 const [speed,setSpeed]=useState<number|null>(null)
 const mounted=useMemo(()=>new Map<number,string>(),[query])
 const [highlight,setHighlight]=useState<number>()
 const target=typeof jump==='number'?jump:undefined
 const nearby=useData<{id:number,idx:number}[]>('photos?'+query+'&around='+target,!!target,'high')
 const index=nearby.data?.find(p=>p.id===target)?.idx
 const compact=!!periods&&zoom<=compactZoom
 packed=packed||compact
 const heading=periods&&!packed?64:0
 const {cols,rowHeight}=compact?compactSize(size.width,zoom):gridSize(size.width,Math.max(36,zoom))
 const {sections,height}=useMemo(()=>layout(periods??[{period:null,n:total,cover:0}],cols,rowHeight,heading,packed),[periods,total,cols,rowHeight,heading,packed])
 // Retain one photo throughout a pinch, including across column changes.
 const pinch=useRef<{period:string|null,index:number,part:number,y:number,value:number,until:number}|null>(null)
 usePinch(ref,(factor,x,y,start)=>{
  const rect=ref.current!.getBoundingClientRect()
  if(start||!pinch.current){
   const hit=photoAnchor({sections,cols,height:rowHeight,heading},(x-rect.left)/rect.width,y-rect.top)
   if(!hit)return
   pinch.current={...hit,y,value:zoom,until:0}
  }
  const pos=pinch.current
  pos.y=y
  pos.until=performance.now()+240
  const last=Math.round(pos.value)
  pos.value=Math.min(maxZoom,Math.max(minZoom,pos.value*factor))
  if(Math.round(pos.value)!==last)onZoom(Math.round(pos.value))
 })
 const geometry=useMemo(()=>periods&&size.width?{sections,cols,rowHeight,heading,origin:size.origin}:undefined,
  [periods,sections,cols,rowHeight,heading,size.origin,size.width])
 useMeasuredGrid(ref,geometry)
 const withRail=!!periods&&periods.length>1
 const railHeight=size.height-size.bar-34
 const seek=(s:Section)=>{
  const el=ref.current!,main=el.closest('main')!
  main.scrollTop+=s.top+el.getBoundingClientRect().top-main.getBoundingClientRect().top-size.bar
 }
 useLayoutEffect(()=>{
  const el=ref.current!,main=el.closest('main')!
  const header=main.querySelector('header')!
  const measure=()=>{
   const r=el.getBoundingClientRect(), container=main.getBoundingClientRect()
   const y=container.top-r.top,bar=header.offsetHeight
   resize({width:el.clientWidth,y,height:main.clientHeight,bar,origin:main.scrollTop-y-bar})
  }
  const observer=new ResizeObserver(measure)
  observer.observe(el)
  observer.observe(main)
  observer.observe(header)
  let idle:number,previousY=main.scrollTop,previousTime=0,velocity=0
  const scroll=()=>{
   const now=performance.now(),y=main.scrollTop
   const elapsed=previousTime?now-previousTime:16
   velocity=scrollVelocity(velocity,y-previousY,elapsed,main.clientHeight)
   previousY=y
   previousTime=now
   measure()
   setSpeed(velocity)
   clearTimeout(idle)
   idle=window.setTimeout(()=>{
    velocity=previousTime=0
    setSpeed(null)
   },145)
  }
  main.addEventListener('scroll',scroll,{passive:true})
  measure()
  return ()=>{clearTimeout(idle);observer.disconnect();main.removeEventListener('scroll',scroll)}
 },[])
 const previous=useRef<{cols:number,height:number,sections:Section[],heading:number,totalHeight:number}|null>(null)
 // Virtualize around the target position immediately, before the layout
 // effect adjusts scrollTop. This keeps the visible image nodes mounted.
 const center=useRef<{hit:ReturnType<typeof photoAnchor>,until:number}>({hit:undefined,until:0})
 const before=previous.current
 let windowY=size.y
 const reflow=before&&size.y+size.height>0&&size.y+size.bar<before.totalHeight&&(before.cols!==cols||before.height!==rowHeight||before.heading!==heading)
 let centerHit:ReturnType<typeof photoAnchor>
 if(reflow&&before){
  const pos=pinch.current
  const gesture=pos&&pos.until>performance.now()&&Math.round(pos.value)===zoom?pos:null
  const middle=(size.height+size.bar)/2
  if(!gesture){
   centerHit=center.current.until>performance.now()?center.current.hit:photoAnchor(before,.5,size.y+middle)
  }
  const hit=gesture??centerHit
  const target=hit&&anchorTop({sections,cols,heading,height:rowHeight},hit)
  const screenY=gesture?gesture.y-(ref.current?.closest('main')?.getBoundingClientRect().top??0):middle
  if(target!==undefined)windowY=target-screenY
  windowY=Math.max(-size.bar,Math.min(windowY,Math.max(-size.bar,height-size.height)))
 }
 useLayoutEffect(()=>{
  if(!size.width)return
  const el=ref.current!,main=el.closest('main')!
  const bar=main.querySelector('header')!.offsetHeight
  const start=main.getBoundingClientRect().top+bar-el.getBoundingClientRect().top
  previous.current={cols,height:rowHeight,sections,heading,totalHeight:height}
  if(target){
   if(nearby.isPending)return
   const middle=index===undefined?undefined:photoCenter({sections,cols,height:rowHeight,heading},index)
   if(middle===undefined){
    onJump?.()
    alert('Could not locate this photo in All Photos.')
    return
   }
   main.scrollTop+=middle-start-(main.clientHeight-bar)/2
   const y=main.getBoundingClientRect().top-el.getBoundingClientRect().top
   resize(old=>({...old,y,bar}))
   setHighlight(target)
   onJump?.()
  }else if(jump){
   const dest=sections.find(s=>anchor(s.period)===jump)
   if(dest){main.scrollTop+=dest.top-start;onJump?.()}
  }else if(reflow){
   center.current={hit:centerHit,until:centerHit?performance.now()+260:0}
   main.scrollTop+=windowY+bar-start
   const y=main.getBoundingClientRect().top-el.getBoundingClientRect().top
   resize(old=>({...old,y,bar}))
  }
 },[size.width,cols,rowHeight,jump,periods,heading,index,nearby.isPending])

 useLayoutEffect(()=>{
  if(!highlight)return
  const grid=ref.current!
  // The target may be in a virtual page that has not arrived yet.
  const observer=new MutationObserver(locate)
  function locate(){
   const tile=grid.querySelector<HTMLElement>('.frame[data-photo="'+highlight+'"]')
   if(!tile)return
   observer.disconnect()
   tile.focus({preventScroll:true})
   tile.animate([{outline:'3px solid #269aff',outlineOffset:'-3px',offset:0},
    {outline:'3px solid #269aff',outlineOffset:'-3px',offset:.75},
    {outline:'3px solid transparent',outlineOffset:'-3px'}],2600)
   setHighlight(undefined)
  }
  observer.observe(grid,{childList:true,subtree:true})
  const timeout=window.setTimeout(()=>setHighlight(undefined),10000)
  locate()
  return ()=>{observer.disconnect();clearTimeout(timeout)}
 },[highlight])
 const {low,high,renderLow,renderHigh,predictedTop,predictedBottom}=
  gridWindow(windowY,size.height,cols,rowHeight,speed??0)
 return <MountedTiles.Provider value={mounted}><div ref={ref} className={'grid'+(rowHeight<90?' dense':'')+(withRail?' with-rail':'')} style={{height}}>
  {withRail&&railHeight>100&&height>railHeight+34&&<DateRail sections={sections} height={railHeight} start={size.y+size.bar} seek={seek}/>}
  {compact&&!!size.width&&<CompactGrid query={query} total={total} pick={pick} cols={cols} height={rowHeight}
    sections={sections} y={windowY} viewport={size.height} bar={size.bar} speed={speed??0}/>}
  {!compact&&!!size.width&&sections.map(s=>{
   if(s.top+s.height<low||s.top>high)return null
   const blocks=[]
   const params=new URLSearchParams(query)
   params.set('grid','1')
   if(periods)params.set('period',anchor(s.period))
   for(const page of gridPages(s,low,high,heading,cols,rowHeight)){
    params.set('offset',String(page.offset))
    params.set('limit',String(page.limit))
    const top=page.top,start=s.top+top,end=start+page.height
    const inView=start<windowY+size.height&&end>windowY
    const predicted=start<predictedBottom&&end>predictedTop
    blocks.push(<Block key={page.offset} column={page.column} upgrade={speed===null&&inView}
      renderTiles={start<renderHigh&&end>renderLow} priority={predicted?'high':inView?'auto':'low'}
      path={'photos?'+params} pick={pick} offset={s.offset+page.offset}
      cols={cols} top={top} height={rowHeight}/>)
   }
   return <section className="photo-section" key={anchor(s.period)} style={{top:s.top,height:s.height}}>
    {heading>0&&<div className="month-heading"><h2>{periodTitle(s.period)}</h2><span>{count(s.n)}</span>
      {s.places?.length&&<span className="month-places" title={s.places.join(' · ')}>{s.places.join(' · ')}</span>}</div>}
    {blocks}
   </section>
  })}
 </div></MountedTiles.Provider>
}

type PickGridPhoto=Pick<Photo,'duration'|'path'|'id'|'description'|'alt'|'taken'|'camera'>&{tiny?:string;label?:string;stamp:string}

// Reuse complete batches when virtual pages remount. A page missing
// thumbnails should pick up newly generated images on the next visit.
function useGridPage(path:string,priority:RequestPriority='auto'){
 return useQuery({
  queryKey:[path],
  queryFn:({signal})=>api<PickGridPhoto[]>(path,undefined,signal,priority),
  staleTime:query=>query.state.data?.every(photo=>photo.tiny)?300_000:15_000
 })
}

// At the threshold the normal per-month pages and the overview pages
// have different boundaries. Carry visible pixels across that one remount.
// Never enable actions on placeholders before the fresh page confirms IDs.
const MountedTiles=createContext<Map<number,string>|null>(null)
function useTileBridge(path:string,offset:number,data:PickGridPhoto[]|undefined,column:number){
 const mounted=useContext(MountedTiles)!
 const placeholder=useMemo(()=>{
  if(data||!mounted.size)return null
  const length=Number(new URLSearchParams(path.slice(path.indexOf('?')+1)).get('limit'))
  const images=Array.from({length},(_,i)=>mounted.get(offset+i))
  if(!images.some(Boolean))return null
  return images.map((src,i)=><span key={i} className="frame" aria-hidden="true"
   style={i===0?{gridColumnStart:'var(--first, '+(column+1)+')'}:undefined}>
   {src&&<img src={'data:image/jpeg;base64,'+src} alt=""/>}
  </span>)
 },[mounted,path,offset,data])
 useLayoutEffect(()=>{
  if(!data)return
  data.forEach((p,i)=>{if(p.tiny)mounted.set(offset+i,p.tiny)})
  return ()=>data.forEach((_,i)=>mounted.delete(offset+i))
 },[mounted,offset,data])
 return placeholder
}

function CompactGrid({query,total,pick,cols,height,sections,y,viewport,bar,speed}:{
 query:string,total:number,pick:SelectPhoto,cols:number,height:number,sections:Section[],y:number,viewport:number,bar:number,speed:number
}){
 const params=new URLSearchParams(query)
 params.set('grid','cached')
 params.set('compact','1')
 const pages=compactPages(total,y,viewport,cols,height,speed)
 const start=Math.max(0,y+bar+8)
 return <div className="compact-grid">
  {pages.map(page=>{
   params.set('offset',String(page.offset))
   params.set('limit',String(page.limit))
   return <div key={page.offset} className="block" style={{top:page.top,gridTemplateColumns:'repeat('+cols+',minmax(0,1fr))',gridAutoRows:height,'--first':page.column+1} as React.CSSProperties}>
    <CompactTiles path={'photos?'+params} offset={page.offset} pick={pick}/>
   </div>
  })}
  {yearBadges(sections,start,y+viewport+32).map(b=>
   <span key={b.label} className="year-badge" style={{top:b.top}}>{b.label}</span>)}
 </div>
}

// Reflow a whole page with grid CSS, without diffing thousands of images
// per frame. Unmounting a distant page aborts its in-flight request.
const CompactTiles=memo(function CompactTiles({path,offset,pick}:{path:string,offset:number,pick:SelectPhoto}){
 const photos=useGridPage(path)
 const placeholder=useTileBridge(path,offset,photos.data,0)
 const selection=useSelection()
 if(!photos.data&&!photos.error)return placeholder
 if(photos.error)return <span role="alert">{photos.error.message}</span>
 return <>{photos.data?.map((p,i)=>{
  const file=p.id<0?{source:'inbox' as const,path:p.path,stamp:p.stamp}:{asset:p.id,path:p.path,stamp:p.stamp}
  return <button key={p.id+':'+p.path} className="frame" data-photo={p.id} data-mark={p.label||undefined}
   aria-label={p.description||p.alt||p.path} title={p.path} aria-pressed={selection.has(file)}
   onKeyDown={e=>selectFocused(e,file,selection)}
   onClick={e=>e.ctrlKey||e.metaKey?selection.toggle(file):pick(p.id,offset+i)}>
   {p.id<0&&!p.tiny&&<><span className="inbox-placeholder" title="Processing">↓</span>
    <img className="mini" loading="lazy" decoding="async" alt="" src={base+'photos/'+p.id+'/cached-thumb'} onError={e=>e.currentTarget.removeAttribute('src')}/></>}
   {p.tiny&&<img src={'data:image/jpeg;base64,'+p.tiny} alt="" decoding="async"/>}
  </button>
 })}</>
})

const Block=memo(function Block({path,pick,offset,column,cols,top,height,upgrade,renderTiles,priority}:{
 column:number,upgrade:boolean,renderTiles:boolean,priority:RequestPriority,
 path:string,pick:SelectPhoto,offset:number,cols:number,top:number,height:number
}){
 // The query stays subscribed as it approaches the viewport. Removing a
 // distant block aborts its fetch through its AbortSignal.
 const photos=useGridPage(path,priority)
 const placeholder=useTileBridge(path,offset,photos.data,column)
 const selection=useSelection()
 const block=useRef<HTMLDivElement>(null)
 const [large,setLarge]=useState<Set<string>>(()=>new Set())
 // Upgrade only settled, visible tiles that exceed the 480px thumbnail.
 // Keep the smaller decoded image in place until the new one can paint.
 const highDPI=height*window.devicePixelRatio>540
 useLayoutEffect(()=>{
  if(!renderTiles||!highDPI){setLarge(old=>old.size?new Set():old);return}
  if(!upgrade||!block.current)return
  const root=block.current.closest('main')
  const observer=new IntersectionObserver(entries=>{
   setLarge(old=>{
    const next=new Set(old)
    for(const entry of entries){
     const id=(entry.target as HTMLElement).dataset.photo!
     if(entry.isIntersecting)next.add(id)
     else next.delete(id)
    }
    return next
   })
  },{root})
  const timer=window.setTimeout(()=>block.current?.querySelectorAll('.frame').forEach(el=>observer.observe(el)),180)
  return ()=>{clearTimeout(timer);observer.disconnect()}
 },[renderTiles,upgrade,highDPI,path,cols,top,height,photos.data])
 const [sharpPath,setSharpPath]=useState(upgrade?path:null)
 useLayoutEffect(()=>{
  if(upgrade)setSharpPath(path)
  else if(!renderTiles)setSharpPath(null)
 },[upgrade,renderTiles,path])
 if(!renderTiles)return null
 const sharp=sharpPath===path
 return <div ref={block} className="block" style={{top,gridTemplateColumns:'repeat('+cols+',minmax(0,1fr))',gridAutoRows:height-2}}>
  {photos.error?<p>{photos.error.message}</p>:placeholder}
  {photos.data?.map((p,i)=>{
   const title=p.description||p.alt||p.path.split('/').pop()
   const file=p.id<0?{source:'inbox' as const,path:p.path,stamp:p.stamp}:{asset:p.id,path:p.path,stamp:p.stamp}
   return <button style={i===0?{gridColumnStart:column+1}:undefined} aria-pressed={selection.has(file)} onKeyDown={e=>selectFocused(e,file,selection)} className="frame" data-mark={p.label||undefined} data-photo={p.id} key={p.id+':'+p.path} onClick={e=>e.ctrlKey||e.metaKey?selection.toggle(file):pick(p.id,i+offset)}
     title={p.path} aria-label={title}>
    {p.tiny&&<img className="mini" src={'data:image/jpeg;base64,'+p.tiny} alt="" decoding="async"/>}
    {(!p.tiny||sharp&&p.id>0)&&<Picture key={p.tiny?"detail":"thumb"} id={p.id} lazy detail={!!p.tiny}/>}
    {p.id>0&&large.has(String(p.id))&&<Picture key="large" id={p.id} detail large viewport="edge=960" prefetch/>}
    {p.duration!=null&&<span className="movie-badge">▶ {duration(p.duration)}</span>}
    <span className="caption">{p.description||p.taken?.slice(0,10)||'Undated'}<small>{p.id<0?'Processing':p.camera}</small></span>
   </button>
  })}
 </div>
})

export function Overview({mode,periods,open}:{mode:Mode,periods:Period[],open:(period:string)=>void}){
 const years=new Map<string,Period[]>()
 for(const p of periods){
  const year=p.period?.slice(0,4)||'Undated'
  if(!years.has(year))years.set(year,[])
  years.get(year)!.push(p)
 }
 const card=(p:Period,text:string,n:number)=><button className="moment" key={text} onClick={()=>open(anchor(p.period))}>
  <Picture id={p.cover} lazy/>
  <span><strong>{text}</strong><small>{count(n)}</small></span>
 </button>
 if(mode==='Years')return <div className="moments years">{Array.from(years,([year,list])=>card(list[0],year,list.reduce((n,p)=>n+p.n,0)))}</div>
 return <>{Array.from(years,([year,list])=><section key={year}>
  <h2>{year}</h2><div className="moments">{list.map(p=>card(p,p.period?months[Number(p.period.slice(5))-1]:year,p.n))}</div>
 </section>)}</>
}
