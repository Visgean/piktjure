import {Fragment,useMemo,useRef,useState,type PointerEvent} from 'react'
import {anchor,magnify,yearMarkers,railInset,count,periodTitle,railYears,railLayout,railHit,type Section} from './dates'

type Props={sections:Section[],height:number,start:number,seek:(s:Section)=>void}

export function DateRail({sections,height,start,seek}:Props){
 const years=useMemo(()=>railYears(sections),[sections])
 const base=useMemo(()=>railLayout(years,height),[years,height])
 const [pointer,setPointer]=useState<number>()
 const rows=useMemo(()=>pointer===undefined?base:magnify(base,pointer),[base,pointer])
 const focus=pointer===undefined?undefined:railHit(base,pointer).section
 const next=sections.findIndex(s=>s.top>start+1)
 const current=next<0?sections.length-1:Math.max(0,next-1)
 const visible=sections[current]
 const active=rows[current].year
 const fraction=Math.min(1,Math.max(0,(start-visible.top)/visible.height))
 const indicator=rows[current].top+rows[current].height*fraction
 const drag=useRef<number|null>(null)
 const last=useRef<Section|undefined>(undefined)
 function close(){setPointer(undefined)}
 function leave(){
  if(drag.current===null)close()
 }
 function point(e:PointerEvent<HTMLDivElement>,press=false){
  const y=e.clientY-e.currentTarget.getBoundingClientRect().top
  setPointer(y)
  const target=railHit(base,y).section
  if(drag.current===null)return
  if(press||last.current!==target){
   last.current=target
   seek(target)
  }
 }
 const peak=useMemo(()=>Math.max(1,...years.map(y=>y.total)),[years])
 const monthPeak=useMemo(()=>Math.max(1,...sections.map(s=>s.n)),[sections])
 const markers=useMemo(()=>yearMarkers(years,rows),[years,rows])
 return <div className="rail-anchor">
  <div className="date-rail" data-active={pointer!==undefined||undefined} style={{height}} role="slider" tabIndex={0}
   aria-label="Browse by year and month" aria-orientation="vertical"
   aria-valuemin={1} aria-valuemax={sections.length} aria-valuenow={current+1}
   aria-valuetext={periodTitle(visible.period)+', '+count(visible.n)+(visible.period?', '+count(active.total)+' in '+active.label:'')}
   onPointerDown={e=>{
    if(!e.isPrimary||e.button!==0)return
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current=e.pointerId
    point(e,true)
   }}
   onPointerMove={e=>{if(e.isPrimary)point(e)}}
   onPointerEnter={e=>{if(e.isPrimary)point(e)}}
   onPointerLeave={e=>{if(e.pointerType!=='touch')leave()}}
   onPointerCancel={()=>{drag.current=null;close()}}
   onLostPointerCapture={e=>{
    drag.current=null
    last.current=undefined
    const under=document.elementFromPoint(e.clientX,e.clientY)
    if(e.pointerType==='touch'||!e.currentTarget.contains(under))leave()
   }}
   onBlur={close}
   onKeyDown={e=>{
    const year=years.indexOf(active)
    let target:Section
    switch(e.key){
     case 'ArrowDown':case 'ArrowRight':target=sections[Math.min(current+1,sections.length-1)];break
     case 'ArrowUp':case 'ArrowLeft':target=sections[Math.max(0,current-1)];break
     case 'PageDown':target=years[Math.min(year+1,years.length-1)].sections[0];break
     case 'PageUp':target=years[Math.max(year-1,0)].sections[0];break
     case 'Home':target=sections[0];break
     case 'End':target=sections[sections.length-1];break
     case 'Escape':close();return
     default:return
    }
    e.preventDefault()
    const row=base[sections.indexOf(target)]
    setPointer(row.top+row.height/2)
    seek(target)
   }}>
   <div aria-hidden="true" className="rail-indicator" style={{top:indicator}}/>
   {markers.map(({year,center,labelTop,show,strength})=>{
    const single=year.sections.length===1
    const current=active===year||single&&focus===year.sections[0]
    return <Fragment key={year.label}>
     {show&&<span aria-hidden="true" className={'rail-label'+(current?' current':'')}
       style={{top:labelTop}}>{year.label}</span>}
     <i aria-hidden="true" className={'rail-line'+(current?' current':'')}
       data-inset={railInset(markers,center)>6||undefined}
       style={{top:center,width:year.total*100/peak+'%',opacity:single?1:1-strength*.72}}/>
    </Fragment>
   })}
   {rows.map(r=>{
    if(!r.weight||r.year.sections.length===1)return null
    const selected=focus===r.section
    const top=Math.round(r.top+r.height/2)
    return <i key={anchor(r.section.period)} aria-hidden="true"
     className={'rail-line'+(selected||visible===r.section?' current':'')}
     data-inset={railInset(markers,top)>6||undefined}
     style={{top,width:r.section.n*100/monthPeak+'%',
      opacity:selected?1:Math.min(1,Math.sqrt(r.weight)*1.5)}}/>
   })}
  </div>
 </div>
}
