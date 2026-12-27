export type Period = {period:string|null, n:number, cover:number, places?:string[]}
export type Mode = 'Years' | 'Months' | 'All Photos'
export const modes:Mode[] = ['Years','Months','All Photos']
export const months = ['January','February','March','April','May','June','July','August','September','October','November','December']
export const count = (n:number) => n.toLocaleString('en-US') + (n===1?' photo':' photos')
export const periodTitle = (p:string|null) => p ? months[Number(p.slice(5))-1]+' '+p.slice(0,4) : 'Undated'
export const anchor = (p:string|null) => p || 'undated'

export type Section = Period & {offset:number,top:number,height:number,firstCol?:number}
// Use the exact row count for each month, including its partially filled last row.
// The viewer index stays relative to the complete filtered result.
export function layout(periods:Period[], cols:number, rowHeight:number, heading:number,packed=false){
 let offset=0,top=0
 const sections:Section[]=periods.map(p=>{
  if(packed){
   const firstCol=offset%cols
   const section={...p,offset,firstCol,top:Math.floor(offset/cols)*rowHeight,height:Math.ceil((firstCol+p.n)/cols)*rowHeight}
   offset+=p.n
   top=Math.ceil(offset/cols)*rowHeight
   return section
  }
  const height=Math.ceil(p.n/cols)*rowHeight+heading
  const section={...p,offset,top,height}
  top+=height
  offset+=p.n
  return section
 })
 return {sections,height:top}
}


// The request and React key depend only on a photo's ordinal within
// its section. A page may start midway across the row after a pinch.
export const pageSize=48
export function gridPages(s:Section,low:number,high:number,heading:number,cols:number,rowHeight:number){
 const origin=s.top+heading
 const shift=s.firstCol??0
 const first=Math.max(0,Math.floor((low-origin)/rowHeight)*cols-shift)
 const last=Math.min(s.n,Math.ceil((high-origin)/rowHeight)*cols-shift)
 const pages=[]
 for(let offset=Math.floor(first/pageSize)*pageSize;offset<last;offset+=pageSize){
  const limit=Math.min(pageSize,s.n-offset)
  const column=(offset+shift)%cols
  const top=heading+Math.floor((offset+shift)/cols)*rowHeight
  const height=Math.ceil((column+limit)/cols)*rowHeight
  pages.push({offset,limit,column,top,height})
 }
 return pages
}

// Keep a full row together even at the smallest zoom.
export function gridSize(width:number,zoom:number){
 const cols=Math.min(100,Math.max(2,Math.round(width/zoom)))
 return {cols,rowHeight:Math.max(1,Math.floor((width+2)/cols))}
}

// Scroll speed is in CSS pixels per millisecond. Discard history on reversal
// and ignore discontinuities such as jumping years with the date rail.
export function scrollVelocity(previous:number,delta:number,elapsed:number,viewport:number){
 if(elapsed>145||Math.abs(delta)>viewport)return 0
 if(!delta)return previous
 const instant=delta/Math.max(4,elapsed)
 return previous*instant>0?previous*.6+instant*.4:instant
}

// Keep request boundaries independent of speed so a prefetched batch becomes
// the visible batch without changing its query key.
export function gridWindow(y:number,viewport:number,cols:number,rowHeight:number,velocity:number){
 const rows=Math.min(5,Math.floor(250/cols))
 const pad=Math.max(2*rowHeight,viewport*.45)
 const travel=Math.sign(velocity)*Math.min(viewport*2,Math.abs(velocity)*180)
 const ahead=velocity?Math.sign(velocity)*Math.max(viewport*.85,Math.abs(travel)):0
 const behind=velocity?Math.min(pad,Math.max(rowHeight,viewport*.15)):pad
 const low=y-(velocity<0?Math.max(pad,-ahead):behind)
 const high=y+viewport+(velocity>0?Math.max(pad,ahead):behind)
 return {rows,low,high,renderLow:y-pad,renderHigh:y+viewport+pad,
  predictedTop:y+travel,predictedBottom:y+travel+viewport}
}

export function zoomPosition(before:{sections:Section[],cols:number,height:number},sections:Section[],start:number,cols:number,rowHeight:number){
 const old=before.sections.find(s=>s.top+s.height>start)
 const next=old&&sections.find(s=>s.period===old.period)
 if(!old||!next)return start
 const first=Math.max(0,Math.floor((start-old.top)/before.height)*before.cols-(old.firstCol??0))
 return next.top+Math.floor((first+(next.firstCol??0))/cols)*rowHeight
}

// Keep implicit sidebar choices out of editable filters. Reset and navigation
// should restore the view's defaults without persisting them in the URL.
export function timelineFilters(page:string,params:URLSearchParams,hideScreenshots:boolean){
 const result=new URLSearchParams(params)
 if(page==='Videos')result.set('media','video')
 if(page==='Screenshots')result.set('screenshot','1')
 if(page==='Cameras'&&!result.has('camera'))result.set('camera','any')
 if(page==='Timeline'&&hideScreenshots&&!result.has('folder')&&!result.has('screenshot')){
  result.set('screenshot','0')
 }
 if(result.get('screenshot')==='all')result.delete('screenshot')
 return result
}

export type RailYear={label:string,sections:Section[],total:number}
export function railYears(sections:Section[]){
 const years:RailYear[]=[]
 for(const section of sections){
  const label=section.period?.slice(0,4)??'Undated'
  if(years.at(-1)?.label!==label)years.push({label,sections:[],total:0})
  const year=years.at(-1)!
  year.sections.push(section)
  year.total+=section.n
 }
 return years
}

// Each month keeps its own slot even when only the year histogram is drawn.
// Hit testing always uses these original slots, independent of pointer history.
export type RailSlot={section:Section,year:RailYear,top:number,height:number,weight:number}
function monthNumber(period:string){
 return Number(period.slice(0,4))*12+Number(period.slice(5))
}

export function railHit(rows:RailSlot[],y:number){
 return rows.find(r=>y<r.top+r.height)??rows[rows.length-1]
}

export function railLayout(years:RailYear[],height:number){
 const rows:RailSlot[]=[]
 const size=height/years.length
 years.forEach((year,i)=>{
  const step=size/year.sections.length
  year.sections.forEach((section,j)=>{
   rows.push({year,section,top:i*size+j*step,height:step,weight:0})
  })
 })
 return rows
}

// A little space between adjacent hairlines keeps dense years legible.
// The lens depends only on the current pointer, never the last painted frame.
export function magnify(base:RailSlot[],y:number){
 const end=base.at(-1)!
 const height=end.top+end.height
 y=Math.max(0,Math.min(height,y))
 const hit=railHit(base,y)
 const index=base.indexOf(hit)
 const fraction=Math.max(0,Math.min(1,(y-hit.top)/hit.height))
 const period=hit.section.period
 const center=period?monthNumber(period):NaN
 const rows=base.map((r,i)=>{
  const p=r.section.period
  const gap=p?Math.abs(monthNumber(p)-center):Infinity
  const distance=i===index?0:gap+Math.sign(i-index)*(.5-fraction)
  const weight=i===index?1:gap<=6?(1+Math.cos(Math.PI*distance/7))/2:0
  return {...r,weight}
 })
 const target=Math.min(20,height/12)
 const middle=rows[index]
 const size=Math.max(middle.height,target)
 const above=index===0?y:Math.min(size*fraction,y*.48)
 const below=index===rows.length-1?height-y:Math.min(size*(1-fraction),(height-y)*.48)
 middle.height=above+below
 function fit(side:RailSlot[],space:number){
  let normal=0,extra=0
  for(const r of side){
   normal+=r.height
   extra+=Math.max(0,target-r.height)*r.weight
  }
  const scale=extra?Math.min(1,space*.72/extra):0
  for(const r of side){
   r.height=r.height*(space-extra*scale)/normal+Math.max(0,target-r.height)*r.weight*scale
  }
 }
 fit(rows.slice(0,index),y-above)
 fit(rows.slice(index+1),height-y-below)
 let top=0
 for(const r of rows){
  r.top=top
  top+=r.height
 }
 return rows
}

// Keep each year directly above its line. The rail has an 18px top inset
// for the first label, even when the annual ticks are only a few pixels apart.
export function yearMarkers(years:RailYear[],rows:RailSlot[]){
 let first=0
 const markers=years.map(year=>{
  const group=rows.slice(first,first+year.sections.length)
  first+=group.length
  const end=group.at(-1)!
  const center=Math.round((group[0].top+end.top+end.height)/2)
  const strength=Math.max(...group.map(r=>r.weight))
  return {year,center,labelTop:center-18,show:false,strength}
 })
 const focus=markers.findIndex(m=>m.strength===1)
 if(focus<0)return markers
 const chosen:number[]=[]
 for(let distance=0;distance<markers.length&&chosen.length<3;distance++){
  for(const i of distance?[focus-distance,focus+distance]:[focus]){
   const m=markers[i]
   if(!m?.year.sections[0].period||chosen.some(top=>Math.abs(top-m.labelTop)<21))continue
   m.show=true
   chosen.push(m.labelTop)
   if(chosen.length===3)break
  }
 }
 return markers
}

// Lines that pass behind a label use the space alongside its digits.
// Preserve their lengths and vertical positions, including during a drag.
export function railInset(markers:ReturnType<typeof yearMarkers>,top:number){
 return markers.some(m=>m.show&&top>=m.labelTop&&top<m.center-1)?44:6
}

// Normalize WheelEvent units. Pinch zoom and sideways gestures stay native.
export function wheelDistance(e:Pick<WheelEvent,'deltaX'|'deltaY'|'deltaMode'|'ctrlKey'|'metaKey'|'shiftKey'>,speed:number,viewport:number){
 if(speed===1||e.ctrlKey||e.metaKey||e.shiftKey||Math.abs(e.deltaX)>=Math.abs(e.deltaY))return 0
 return e.deltaY*speed*(e.deltaMode===1?16:e.deltaMode===2?viewport:1)
}
