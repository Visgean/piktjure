import test from 'node:test'
import assert from 'node:assert/strict'
import {layout,photoCenter,periodTitle} from './.test/dates.js'

test('partial month rows and the undated section keep their viewer offsets at every zoom',()=>{
 const periods=[{period:'2026-10',n:43},{period:'2025-09',n:1},{period:null,n:3260}]
 for(let cols=2;cols<=40;cols++){
  const {sections,height}=layout(periods,cols,150,64)
  assert.deepEqual(sections.map(s=>s.offset),[0,43,44])
  assert.equal(sections[1].top,Math.ceil(43/cols)*150+64)
  assert.equal(sections[2].top,sections[1].top+214)
  assert.equal(height,sections[2].top+Math.ceil(3260/cols)*150+64)
  assert.deepEqual(sections.map(s=>periodTitle(s.period)),['October 2026','September 2025','Undated'])
 }
})
test('folder grids reserve no header space',()=>{
 assert.equal(layout([{period:null,n:9}],4,90,0).height,270)
 assert.equal(layout([],4,90,64).height,0)
})

import {gridSize,zoomPosition} from './.test/dates.js'
test('dense grids stay square and within the photo API page limit',()=>{
 for(const width of [320,960,1920,3840,5120]){
  const {cols,rowHeight}=gridSize(width,36)
  assert.ok(cols*5<=500)
  assert.ok(Math.abs((width+2)/cols-rowHeight)<1)
  assert.ok(cols>gridSize(width,90).cols)
 }
})
test('zoom retains the visible month and its first visible photo row',()=>{
 const periods=[{period:'2022-05',n:73},{period:'2022-06',n:1500},{period:null,n:3}]
 const before={...layout(periods,5,180,64),cols:5,height:180}
 const after=layout(periods,25,36,64)
 const start=before.sections[1].top+21*180
 assert.equal(zoomPosition(before,after.sections,start,25,36),after.sections[1].top+4*36)
})

import {timelineFilters} from './.test/dates.js'
test('Photos applies the screenshot preference unless the user overrides it',()=>{
 const query=(page,args='',hide=true)=>timelineFilters(page,new URLSearchParams(args),hide).toString()
 assert.equal(query('Timeline','year=2024'),'year=2024&screenshot=0')
 assert.equal(query('Timeline','',false),'')
 assert.equal(query('Timeline','screenshot=all'),'')
 assert.equal(query('Timeline','screenshot=1'),'screenshot=1')
 assert.equal(query('Timeline','screenshot=0',false),'screenshot=0')
 assert.equal(query('Screenshots'),'screenshot=1')
 assert.equal(query('Public','public=true'),'public=true')
 assert.equal(query('Folders','folder=public'),'folder=public')
 assert.equal(query('Map'),'')
})
test('Camera Photos scopes the gallery without changing the editable filter state',()=>{
 const input=new URLSearchParams('year=2023&lens=XF')
 const result=timelineFilters('Cameras',input,true)
 assert.equal(result.toString(),'year=2023&lens=XF&camera=any')
 assert.equal(input.has('camera'),false)
 input.set('camera','X-T3')
 assert.equal(timelineFilters('Cameras',input,true).get('camera'),'X-T3')
})

import {railYears,railLayout,railHit,magnify} from './.test/dates.js'
test('monthly lines stay anchored under the pointer in either direction',()=>{
 const dates=Array.from({length:48},(_,i)=>new Date(Date.UTC(2021,i,1)).toISOString().slice(0,7))
 for(const ordered of [dates,[...dates].reverse()]){
  const sections=layout([...ordered,null].map((period,i)=>({period,n:i+1})),8,122,64).sections
  const years=railYears(sections)
  for(const height of [260,650,1100]){
   const base=railLayout(years,height)
   for(const [i,target] of sections.entries()){
    const y=height/years.length*(target.period?(i+.3)/12:4.5)
    assert.equal(railHit(base,y).section,target)
    const expanded=magnify(base,y)
    const expected=target.period?sections.slice(Math.max(0,i-6),Math.min(48,i+7)):[target]
    assert.deepEqual(expanded.filter(r=>r.weight>0).map(r=>r.section),expected)
    assert.equal(expanded[i].weight,1)
    assert.equal(railHit(expanded,y).section,target)
    assert.ok(Math.abs(expanded.at(-1).top+expanded.at(-1).height-height)<.001)
    for(const row of expanded){
     assert.ok(row.height>0)
     assert.equal(railHit(expanded,row.top+row.height/2),row)
    }
   }
   assert.equal(railHit(base,-100).section,sections[0])
   assert.equal(railHit(base,height+100).section,sections.at(-1))
  }
 }
})

test('sparse filters keep the six calendar month cutoff on each side',()=>{
 const dates=['2022-06','2022-07','2023-01','2023-07','2023-08',null]
 const sections=layout(dates.map(period=>({period,n:1})),8,122,64).sections
 const base=railLayout(railYears(sections),600)
 const expanded=magnify(base,250)
 assert.deepEqual(expanded.filter(r=>r.weight>0).map(r=>r.section),sections.slice(1,4))
})

test('the histogram tracks the pointer immediately on a full sweep and reversal',()=>{
 const dates=Array.from({length:240},(_,i)=>new Date(Date.UTC(2001,i,1)).toISOString().slice(0,7))
 const sections=layout(dates.map(period=>({period,n:1})),8,122,64).sections
 const base=railLayout(railYears(sections),720)
 const full=magnify(base,361.5)
 assert.equal(full[120].height,20)
 assert.ok(full[126].top+full[126].height-full[114].top>140)
 for(let i=1;i<=6;i++){
  assert.ok(full[120+i].height<full[119+i].height)
  assert.ok(full[120-i].height<full[121-i].height)
 }
 for(const step of [1,4,10,20,-1,-10]){
  for(let y=step>0?0:720;y>=0&&y<=720;y+=step){
   const rows=magnify(base,y)
   const hit=rows.findIndex(r=>r.weight===1)
   assert.equal(hit,Math.min(239,Math.floor(y/3)))
   assert.ok(rows[hit].top<=y+.001&&rows[hit].top+rows[hit].height>=y-.001)
   assert.ok(rows.every(r=>r.height>0&&r.height<=20.001))
  }
 }
})

test('collapsed year totals include all filtered months',()=>{
 const periods=[
  {period:'2024-12',n:15},{period:'2024-05',n:5},
  {period:'2023-08',n:10},{period:null,n:1}
 ]
 const years=railYears(layout(periods,6,150,64).sections)
 assert.deepEqual(years.map(y=>y.total),[20,10,1])
})

import {wheelDistance} from './.test/dates.js'
test('faster photo scrolling respects native mode, pinch zoom and horizontal movement',()=>{
 const wheel={deltaX:0,deltaY:-100,deltaMode:0}
 assert.equal(wheelDistance(wheel,2.5,900),-250)
 assert.equal(wheelDistance(wheel,1,900),0)
 assert.equal(wheelDistance({...wheel,deltaMode:1,deltaY:3},2.5,900),120)
 assert.equal(wheelDistance({...wheel,deltaMode:2,deltaY:1},2,900),1800)
 for(const modifier of ['ctrlKey','metaKey','shiftKey']){
  assert.equal(wheelDistance({...wheel,[modifier]:true},3,900),0)
 }
 assert.equal(wheelDistance({...wheel,deltaX:200},3,900),0)
})

import {scrollVelocity,gridWindow} from './.test/dates.js'
test('predictive scrolling flips immediately on reversal and ignores year jumps',()=>{
 const first=scrollVelocity(0,160,16,800)
 assert.equal(first,10)
 const forward=scrollVelocity(first,80,16,800)
 assert.ok(forward>5&&forward<10)
 const reverse=scrollVelocity(forward,-64,16,800)
 assert.equal(reverse,-4)
 assert.equal(scrollVelocity(reverse,60000,12,800),0)
 assert.equal(scrollVelocity(reverse,-30,180,800),0)
 assert.ok(Number.isFinite(scrollVelocity(0,50,0,800)))
})
test('grid requests cover the projected viewport in either direction with stable batch keys',()=>{
 const y=4000,height=800
 for(const zoom of [36,72,180,330]){
  const {cols,rowHeight}=gridSize(1920,zoom)
  const idle=gridWindow(y,height,cols,rowHeight,0)
  assert.equal(y-idle.low,idle.high-y-height)
  for(const velocity of [-100,-4,-1,1,4,100]){
   const w=gridWindow(y,height,cols,rowHeight,velocity)
   const travel=Math.max(-1600,Math.min(1600,velocity*180))
   assert.equal(w.predictedTop,y+travel)
   assert.equal(w.predictedBottom,y+height+travel)
   assert.ok(w.low<=Math.min(y,w.predictedTop))
   assert.ok(w.high>=Math.max(y+height,w.predictedBottom))
   assert.ok(w.low>=y-2*height&&w.high<=y+3*height)
   assert.equal(w.rows,idle.rows)
   assert.ok(w.rows*cols<=250)
   assert.equal(w.renderHigh,idle.renderHigh)
   assert.equal(w.renderLow,idle.renderLow)
   if(velocity>0)assert.ok(w.high>idle.high&&w.low>idle.low)
   else assert.ok(w.low<idle.low&&w.high<idle.high)
  }
 }
})

import {yearMarkers,railInset} from './.test/dates.js'
test('year labels sit above annual bars and leave the magnified lines clear',()=>{
 const dates=Array.from({length:360},(_,i)=>new Date(Date.UTC(1995,i,1)).toISOString().slice(0,7))
 for(const order of [dates,[...dates].reverse()]){
  const sections=layout([...order,null].map(period=>({period,n:1})),8,122,64).sections
  const years=railYears(sections)
  for(const height of [160,800]){
   const base=railLayout(years,height)
   for(const rows of [base,magnify(base,0),magnify(base,height*.5),magnify(base,height)]){
    const markers=yearMarkers(years,rows)
    const labels=markers.filter(m=>m.show)
    assert.equal(labels.length,rows===base?0:3)
    const target=rows.find(r=>r.weight===1)
    if(target?.section.period)assert.ok(labels.some(m=>m.year===target.year))
    if(height===800&&target?.year===years[15])assert.deepEqual(labels.map(m=>m.year),years.slice(14,17))
    assert.ok(labels.every(m=>m.year.label!=='Undated'&&m.labelTop>=-18&&m.labelTop+18===m.center))
    assert.ok(labels.every((m,i)=>!i||m.labelTop-labels[i-1].labelTop>=21))
    for(const label of labels){
     assert.equal(railInset(markers,label.center),6)
     for(let top=label.labelTop;top<label.labelTop+16;top++){
      assert.ok(railInset(markers,top)>6+36)
     }
    }
   }
  }
 }
})

import {allPhotosLink,personFilters,readRoute,galleryPath,pages,capturePosition,restorePosition,remember,recall,clearPositions} from './.test/navigation.js'
test('gallery paths retain nested folder names, filters and viewer context',()=>{
 const folder='Public/Český Krumlov/100% #1? +&'
 const legacy=readRoute('/?page=Folders&'+new URLSearchParams({folder,q:'walk? +#'}))
 assert.equal(legacy.path,'/folders/Public/%C4%8Cesk%C3%BD%20Krumlov/100%25%20%231%3F%20%2B%26?q=walk%3F+%2B%23')
 assert.equal(readRoute(legacy.path).params.get('folder'),folder)
 assert.equal(readRoute('/?page=Public&public=true').path,'/public')
 assert.equal(readRoute('/').path,'/photos')
 assert.equal(readRoute('/photos/342').photo,342)
 for(const page of pages){
  const filters=new URLSearchParams({year:'2023'})
  if(page==='Folders')filters.set('folder',folder)
  const path=galleryPath(page,filters)
  assert.equal(readRoute(path).page,page)
  const viewer=readRoute(galleryPath(page,filters,123))
  assert.equal(viewer.path,path)
  assert.equal(viewer.photo,123)
  assert.equal(viewer.params.get('year'),'2023')
 }
})
test('scroll restoration follows the same month and row through resizes and new imports',()=>{
 const periods=[{period:'2024-06',n:40},{period:'2022-05',n:2150},{period:null,n:76}]
 const before={...layout(periods,5,160,64),origin:8,cols:5,rowHeight:160,heading:64}
 const after={...layout([{period:'2025-03',n:400},...periods],8,100,64),origin:10,cols:8,rowHeight:100,heading:64}
 for(const s of before.sections){
  for(const delta of [1,65,215,s.height-1]){
   const top=s.top+before.origin+delta
   assert.equal(restorePosition(capturePosition(top,before),before),top)
  }
 }
 const saved=capturePosition(8+before.sections[1].top+64+160*20+31,before)
 assert.equal(restorePosition(saved,after),10+after.sections[2].top+64+100*12+31)
 assert.equal(restorePosition(saved),saved.top)
 assert.equal(restorePosition(capturePosition(0,before),after),0)
})
test('positions stay independent and unavailable local storage does not prevent navigation',()=>{
 const data=new Map()
 const descriptor=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
 try{
  Object.defineProperty(globalThis,'localStorage',{configurable:true,value:{getItem:k=>data.get(k),setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}})
  remember('/photos',{top:1234})
  remember('/folders/Public',{top:456})
  assert.equal(recall('/photos').top,1234)
  assert.equal(recall('/folders/Public').top,456)
  clearPositions()
  remember('/photos',{top:12})
  assert.equal(recall('/photos'),undefined)
  Object.defineProperty(globalThis,'localStorage',{configurable:true,get(){throw Error('disabled')}})
  assert.equal(recall('/photos'),undefined)
  remember('/photos',{top:55})
 }finally{
  if(descriptor)Object.defineProperty(globalThis,'localStorage',descriptor)
  else delete globalThis.localStorage
 }
})

import {reviewShortcut,toggleSelection} from './.test/reviewKeys.js'
test('X selects and Delete marks a file and processing shortcuts stay in the inbox',()=>{
 for(const inbox of [true,false]){
  for(const key of ['x','X']){
   for(const red of [true,false])assert.deepEqual(reviewShortcut(key,inbox,red),{action:'select',advance:false})
   assert.deepEqual(reviewShortcut('Delete',inbox,false),{action:'red',advance:false})
   assert.equal(reviewShortcut('Delete',inbox,true),undefined)
   assert.equal(reviewShortcut('Backspace',inbox,false),undefined)
  }
 }
 for(const key of ['+','-','0'])assert.equal(reviewShortcut(key,false,false),undefined)
 assert.deepEqual(reviewShortcut('-',true,false),{action:'red',advance:true})
 assert.deepEqual(reviewShortcut('+',true,false),{action:'green',advance:true})
})

test('selection toggles exact files and preserves distinct copies',()=>{
 const first={asset:1,path:'a.jpg',stamp:'one'}
 const second={...first,path:'public/a.jpg'}
 const both=toggleSelection(toggleSelection(new Map(),first),second)
 assert.equal(both.size,2)
 assert.deepEqual([...toggleSelection(both,{...first}).values()],[second])
 assert.equal(toggleSelection(both,{...first,stamp:'changed'}).size,3)
})

import {listenPinch,zoomAxis} from './.test/pinch.js'
test('pinching takes over zoom locally and leaves plain scrolling alone',()=>{
 const el=new EventTarget(),calls=[]
 const off=listenPinch(el,(...args)=>calls.push(args))
 function send(type,props){
  const event=Object.assign(new Event(type,{cancelable:true}),props)
  el.dispatchEvent(event)
  return event.defaultPrevented
 }
 const wheel={ctrlKey:true,deltaY:-10,clientX:40,clientY:20}
 assert.equal(send('wheel',{...wheel,ctrlKey:false}),false)
 assert.equal(send('wheel',wheel),true)
 assert.ok(calls[0][0]>1)
 assert.deepEqual(calls[0].slice(1),[40,20,true])
 const finger={clientX:0,clientY:10}
 assert.equal(send('touchstart',{touches:[finger]}),false)
 assert.equal(send('touchstart',{touches:[finger,{...finger,clientX:20}]}),true)
 send('touchmove',{touches:[finger,{...finger,clientX:30}]})
 assert.deepEqual(calls.at(-1),[1.5,15,10,false])
 send('touchend',{touches:[]})
 off()
 assert.equal(send('wheel',wheel),false)
 assert.equal(zoomAxis(400,400,80,40,2,4).scroll,200)
 assert.equal(zoomAxis(400,400,200,40,4,2).scroll,80)
 assert.deepEqual(zoomAxis(800,300,0,400,1,2),{size:800,scroll:0})
 assert.deepEqual(zoomAxis(800,300,0,400,2,4),{size:1200,scroll:200})
 assert.deepEqual(reviewShortcut('=',true,false),reviewShortcut('+',true,false))
 assert.equal(reviewShortcut('=',false,false),undefined)
})

test('WebKit zoom uses incremental scale, with no duplicate wheel zoom',()=>{
 const el=new EventTarget()
 el.getBoundingClientRect=()=>({left:0,top:0,width:400,height:500})
 const calls=[]
 const off=listenPinch(el,(...args)=>calls.push(args))
 for(const scale of [1,1.5,3]){
  el.dispatchEvent(Object.assign(new Event(scale===1?'gesturestart':'gesturechange',{cancelable:true}),{scale}))
  el.dispatchEvent(Object.assign(new Event('wheel',{cancelable:true}),{ctrlKey:true,deltaY:-5}))
 }
 assert.deepEqual(calls,[[1,200,250,true],[1.5,200,250,false],[2,200,250,false]])
 off()
})

test('Videos keeps the video filter when opening a viewer route',()=>{
 const route=readRoute(galleryPath('Videos',new URLSearchParams('year=2026'),12))
 assert.equal(route.page,'Videos')
 assert.equal(timelineFilters(route.page,route.params,false).get('media'),'video')
 assert.equal(timelineFilters('Timeline',route.params,false).has('media'),false)
})

import {gridPages} from './.test/dates.js'
test('mobile rows stay full across months and page requests survive pinch zoom',()=>{
 const periods=[3,97,1,345,27,9].map((n,i)=>({period:String(i),n}))
 let requests
 for(const cols of [2,3,4,5,7,9,16,24,51,100]){
  const {sections,height}=layout(periods,cols,80,0,true)
  const keys=[]
  let count=0
  for(const s of sections){
   for(const p of gridPages(s,0,height,0,cols,80)){
    keys.push([s.period,p.offset,p.limit])
    for(let i=0;i<p.limit;i++){
     const y=(s.top+p.top)/80+Math.floor((i+p.column)/cols)
     assert.equal(y*cols+(i+p.column)%cols,count++)
    }
   }
  }
  assert.equal(height,Math.ceil(count/cols)*80)
  if(requests)assert.deepEqual(keys,requests)
  requests=keys
 }
})
test('virtual pages include every visible tile for both grid layouts',()=>{
 for(const cols of [2,5,9,17,99])for(const packed of [true,false]){
  const heading=packed?0:64
  const {sections,height}=layout([{period:'a',n:53},{period:'b',n:401}],cols,90,heading,packed)
  for(const s of sections)for(let y=0;y<height;y+=405){
   const pages=gridPages(s,y,y+460,heading,cols,90)
   for(let i=0;i<s.n;i++){
    const top=s.top+heading+Math.floor((i+(s.firstCol??0))/cols)*90
    if(top<y+460&&top+90>y)assert.ok(pages.some(p=>i>=p.offset&&i<p.offset+p.limit))
   }
  }
 }
})
import {listenSwipe} from './.test/pinch.js'
test('swipes navigate only on deliberate one-finger horizontal movement at fit',()=>{
 const el=new EventTarget(),moves=[]
 let zoom=false
 el.classList={contains:()=>zoom}
 el.clientWidth=390
 const stop=listenSwipe(el,d=>moves.push(d))
 function send(type,x,y=100,count=1){
  const pt={clientX:x,clientY:y,identifier:1}
  el.dispatchEvent(Object.assign(new Event(type,{cancelable:true}),{
   touches:type==='touchend'?[]:Array(count).fill(pt),changedTouches:[pt]
  }))
 }
 for(const [a,b,y] of [[250,80,112],[80,220,110],[200,192,100],[200,120,255]]){
  send('touchstart',a);send('touchend',b,y)
 }
 send('touchstart',250);send('touchstart',250,100,2);send('touchend',50)
 send('touchstart',250);send('touchcancel',230);send('touchend',50)
 zoom=true;send('touchstart',250);send('touchend',50)
 stop();zoom=false;send('touchstart',250);send('touchend',50)
 assert.deepEqual(moves,[1,-1])
})

import {compactSize,compactPages,photoAnchor,anchorTop,yearBadges} from './.test/dates.js'

test('far zoom packs landscape rows across month and year boundaries',()=>{
 const {cols,rowHeight}=compactSize(1205,22)
 assert.deepEqual([cols,rowHeight],[55,13])
 const periods=[{period:'2026-02',n:12},{period:'2026-01',n:50},{period:'2025-12',n:700},{period:null,n:25}]
 const sheet=layout(periods,cols,rowHeight,0,true)
 assert.equal(sheet.height,Math.ceil(787/55)*13)
 const grid={...sheet,cols,height:rowHeight,heading:0}
 for(let i=0;i<787;i++){
  const y=(Math.floor(i/cols)+.4)*rowHeight
  const p=photoAnchor(grid,(i%cols+.5)/cols,y)
  const s=grid.sections.find(s=>s.period===p.period)
  assert.equal(s.offset+p.index,i)
  assert.ok(Math.abs(anchorTop(grid,p)-y)<.00001)
  const normal={...layout(periods,7,172,64),cols:7,height:172,heading:64}
  const dest=normal.sections.find(s=>s.period===p.period)
  assert.ok(Math.abs(anchorTop(normal,p)-(dest.top+64+(Math.floor(p.index/7)+.4)*172))<.001)
 }
})
test('year markers pin, yield to the next year, and label undated photos',()=>{
 const sections=layout([{period:'2024-12',n:500},{period:'2025-01',n:1000},{period:null,n:100}],50,12,0,true).sections
 assert.deepEqual(yearBadges(sections,40,90),[{label:'2024',top:40}])
 assert.deepEqual(yearBadges(sections,100,170),[{label:'2025',top:120},{label:'2024',top:88}])
 assert.deepEqual(yearBadges(sections,120,160),[{label:'2025',top:120}])
 assert.equal(yearBadges(sections,360,400)[0].label,'Undated')
})
test('60k dense grid uses bounded stable pages without dropping or duplicating a row',()=>{
 for(const z of [18,22,23,36,48]){
  const {cols,rowHeight}=compactSize(1205,z)
  for(const speed of [-12,0,12])for(const y of [0,500,4500,Math.ceil(60000/cols)*rowHeight-800]){
   const pages=compactPages(60000,y,800,cols,rowHeight,speed)
   assert.ok(pages.length<45)
   assert.ok(pages[0].offset<=Math.floor(y/rowHeight)*cols)
   assert.ok(pages.at(-1).offset+pages.at(-1).limit>=Math.min(60000,Math.ceil((y+800)/rowHeight)*cols))
   pages.forEach(({offset,limit,column,top},i)=>{
    assert.equal(offset%240,0)
    assert.equal(top/rowHeight*cols+column,offset)
    assert.ok(offset+limit<=60000)
    if(i)assert.equal(offset,pages[i-1].offset+pages[i-1].limit)
   })
  }
 }
})

test('face navigation opens the full timeline for the selected name',()=>{
 const route=readRoute(galleryPath('Timeline',personFilters('Jo & Zoë')))
 assert.equal(route.page,'Timeline')
 assert.deepEqual(Object.fromEntries(route.params),{person:'Jo & Zoë',screenshot:'all'})
 const unnamed=readRoute(galleryPath('Timeline',personFilters(123)))
 assert.deepEqual(Object.fromEntries(unnamed.params),{face:'123',screenshot:'all'})
})

test('Show in All Photos consumes the target and drops the original filters',()=>{
 const target=readRoute(allPhotosLink(123,false))
 assert.equal(target.path,'/photos')
 assert.equal(target.focus,123)
 assert.equal(target.photo,undefined)
 assert.equal(readRoute(target.path).focus,undefined)
 const shot=readRoute(allPhotosLink(456,true))
 assert.equal(shot.focus,456)
 assert.equal(shot.path,'/photos?screenshot=all')
 assert.equal(readRoute('/photos?focus=-1').focus,undefined)
})

test('All Photos targets the exact row across packed months, headings and undated items',()=>{
 const periods=[{period:'2026-03',n:5},{period:'2025-02',n:7},{period:null,n:3}]
 for(const order of [periods,[periods[1],periods[0],periods[2]]]){
  for(const packed of [true,false]){
   const heading=packed?0:64, height=packed?14:120, cols=4
   const {sections}=layout(order,cols,height,heading,packed)
   const grid={sections,cols,height,heading}
   assert.equal(photoCenter(grid,0),heading+height/2)
   assert.equal(photoCenter(grid,7),packed?1.5*height:2*heading+2.5*height)
   assert.equal(photoCenter(grid,14),packed?3.5*height:3*heading+4.5*height)
   assert.equal(photoCenter(grid,15),undefined)
  }
 }
})

test('inbox links preserve the temporary photo ID and Processing file identity',()=>{
 const id=-4503599627370496
 assert.equal(readRoute(galleryPath('Timeline',new URLSearchParams(),id)).photo,id)
 assert.equal(readRoute(allPhotosLink(id,false)).focus,id)
 const item='phone + #1.jpg|123:456:789'
 assert.equal(readRoute(galleryPath('Processing',new URLSearchParams({item}))).params.get('item'),item)
})
