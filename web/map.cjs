// Bundle public-domain Natural Earth boundaries. No network requests at runtime.
const fs=require('node:fs')
const topology=require('world-atlas/countries-110m.json')
const data=require('topojson-client').feature(topology,topology.objects.countries)
fs.writeFileSync('public/land.json',JSON.stringify(data))
