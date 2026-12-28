import { useEffect, useRef, useState } from 'react';
import L from 'leaflet';
import 'leaflet/dist/leaflet.css';
import { api, base, type Pick } from './api';
type Cluster = {
  lat: number;
  lon: number;
  id: number;
  n: number;
  inferred: number;
  north: number;
  south: number;
  east: number;
  west: number;
};
export function Atlas({
  query,
  pick,
  filter
}: {
  query: string;
  pick: Pick;
  filter: (box: string) => void;
}) {
  const [tileError,setTileError]=useState(false);
  const el = useRef<HTMLDivElement>(null);
  const instance = useRef<L.Map | null>(null);
  useEffect(() => {
    const focus=new URLSearchParams(query)
    const lat=Number(focus.get('lat')),lon=Number(focus.get('lon'))
    const centered=focus.has('lat')&&focus.has('lon')&&Math.abs(lat)<=90&&Math.abs(lon)<=180
    const map = L.map(el.current!, {
      minZoom: 1,
      maxZoom: 19,
      attributionControl: false,
      maxBounds: [[-86, -190], [86, 190]]
    }).setView(centered?[lat,lon]:[44,12],centered?13:3);
    instance.current = map;
    const labels = L.layerGroup(), markers = L.layerGroup().addTo(map);
    const offline = L.layerGroup([labels]);
    const local = L.tileLayer(base + 'tiles/{z}/{x}/{y}.png', {noWrap:true, maxZoom:19});
    const streets = L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
      maxZoom:19, noWrap:true, referrerPolicy:'origin', updateWhenIdle:true,
      attribution:'&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer">OpenStreetMap contributors</a>'
    });
    L.control.attribution({prefix:false}).addTo(map);
    const key='piktjure.map.provider';
    let selected = 'offline';
    try { selected = localStorage.getItem(key) || selected } catch {}
    const layer = selected==='osm' ? streets : selected==='local' ? local : offline;
    setTileError(false);
    for(const tiles of [local,streets]){
      tiles.on('tileerror',()=>{if(map.hasLayer(tiles))setTileError(true)});
      tiles.on('tileload',()=>{if(map.hasLayer(tiles))setTileError(false)});
    }
    layer.addTo(map);
    L.control.layers({
      'Offline':offline, 'OpenStreetMap (online)':streets, 'Local tiles':local
    }, {}, {collapsed:false}).addTo(map);
    map.on('baselayerchange',e=>{
      setTileError(false);
      try { localStorage.setItem(key,e.layer===streets?'osm':e.layer===local?'local':'offline') } catch {}
    });
    let live = true,
      sequence = 0;
    let places: [number, number, string][] = [];
    fetch('/land.json').then(r => r.json()).then(data => {
      if (live) L.geoJSON(data, {
        interactive: false,
        style: {
          color: 'var(--coast)',
          weight: 0.8,
          fillColor: 'var(--land)',
          fillOpacity: 0.82
        }
      }).addTo(offline);
    }).catch(() => {
      // An offline development build can supply an equirectangular image.
      if (!live) return;
      const earth = new Image();
      earth.onload = () => {
        if (!live) return;
        const canvas = document.createElement('canvas');
        canvas.width = canvas.height = earth.width;
        const ctx = canvas.getContext('2d')!;
        for (let i = 0; i < canvas.height; i++) {
          const lat = Math.atan(Math.sinh(Math.PI * (1 - 2 * i / canvas.height)));
          ctx.drawImage(earth, 0, (.5 - lat / Math.PI) * earth.height, earth.width, 1, 0, i, canvas.width, 1);
        }
        L.imageOverlay(canvas.toDataURL(), [[-85.051129, -180], [85.051129, 180]], {
          opacity: .6
        }).addTo(offline);
      };
      earth.src = '/earth.jpg';
    });
    fetch('/places.json').then(r => r.json()).then(data => {
      places = data;
      if (live) label();
    });
    function label() {
      if(!map.hasLayer(offline))return;
      labels.clearLayers();
      const occupied = new Set<string>();
      for (const [lat, lon, name] of places) {
        if (!map.getBounds().contains([lat, lon])) continue;
        const p = map.latLngToContainerPoint([lat, lon]),
          key = Math.round(p.x / 100) + ':' + Math.round(p.y / 44);
        if (occupied.has(key)) continue;
        occupied.add(key);
        L.marker([lat, lon], {
          interactive: false,
          icon: L.divIcon({
            className: 'place',
            html: name,
            iconSize: [100, 18]
          })
        }).addTo(labels);
      }
    }
    async function load() {
      label();
      const ticket = ++sequence,
        params = new URLSearchParams(query);
      params.set('zoom', String(map.getZoom()));
      if(!params.has('bbox')) params.set('bbox',map.getBounds().pad(.1).toBBoxString());
      const data = await api<Cluster[]>('map?' + params);
      if (!live || ticket !== sequence) return;
      markers.clearLayers();
      const viewport=map.getBounds().pad(.1);
      for (const c of data) {
        if(!viewport.contains([c.lat,c.lon])) continue;
        const size = c.n === 1 ? 38 : 46;
        const icon = L.divIcon({
          className: 'cluster'+(c.inferred?' estimated':''),
          iconSize: [size, size],
          html: c.n === 1 ? '<img alt="" src="' + base + 'photos/' + c.id + '/thumb"/>' : String(c.n)
        });
        L.marker([c.lat, c.lon], {
          icon,
          zIndexOffset: 1000
        }).addTo(markers).on('click', () => {
          if (c.n === 1) pick(c.id);else if (c.west === c.east && c.south === c.north || map.getZoom() === 19) filter([c.west - .0001, c.south - .0001, c.east + .0001, c.north + .0001].join(','));else map.fitBounds([[c.south, c.west], [c.north, c.east]], {
            maxZoom: map.getZoom() + 4,
            padding: [45, 45]
          });
        });
      }
    }
    offline.on('add',label);
    map.on('moveend', load);
    load();
    return () => {
      live = false;
      map.remove();
    };
  }, [query]);
  return <div className="atlas"><div ref={el} />{tileError&&<span className="tile-error" role="status">Tiles unavailable. Try Offline.</span>}<button className="primary" onClick={() => filter(instance.current!.getBounds().toBBoxString())}>Browse this area ↗</button></div>;
}
