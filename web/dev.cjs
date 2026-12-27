// Development assets live in a private temporary directory served by Go.
const fs = require('node:fs')
const path = require('node:path')
const webpack = require('webpack')
const crypto = require('node:crypto')
const output = process.argv[2]
const digest = data => crypto.createHash('sha256').update(data).digest('hex').slice(0,16)
const compiler = webpack({
  mode:'development', devtool:false,
  optimization:{emitOnErrors:false},
  entry:['./reload.cjs','./src/main.tsx'],
  output:{path:output,filename:'main.js',publicPath:'/'},
  resolve:{extensions:['.tsx','.ts','.js','.json']},
  module:{rules:[{test:/\.tsx?$/,loader:path.resolve('dev-loader.cjs')}]},
  plugins:[new webpack.HotModuleReplacementPlugin()]
})
compiler.hooks.thisCompilation.tap('templates', compilation => {
  for (const file of ['index.html','src/design.css']) compilation.fileDependencies.add(path.resolve(file))
  compilation.contextDependencies.add(path.resolve('public'))
})
// The Go watcher keeps serving the last good bundle while webpack sleeps.
let sleep
const idleMs=Number(process.env.PIKTJURE_DEV_IDLE_MS || 120000)
compiler.hooks.watchRun.tap('Idle',()=>clearTimeout(sleep))
let last
compiler.watch({aggregateTimeout:70}, (err,stats)=>{
  clearTimeout(sleep)
  if(idleMs>0) sleep=setTimeout(()=>process.exit(75),idleMs)

  if (err || stats.hasErrors()) {
    console.error(err || stats.toString({all:false,errors:true}))
    return
  }
  const html = fs.readFileSync('index.html','utf8')
    .replace('/src/main.tsx','/main.js').replace('/src/design.css','/design.css')
  const css = fs.readFileSync('node_modules/leaflet/dist/leaflet.css','utf8')+
    fs.readFileSync('src/design.css','utf8')
  for(const name of ['earth.jpg','land.json']){
    const source=path.join('dist',name), target=path.join(output,name)
    if(!fs.existsSync(target) && fs.existsSync(source))fs.copyFileSync(source,target)
  }
  fs.cpSync('public',output,{recursive:true})
  const version = JSON.stringify({js:stats.hash,html:digest(html),css:digest(css)})
  fs.writeFileSync(path.join(output,'design.css'),css)
  fs.writeFileSync(path.join(output,'index.html'),html)
  // Publish only after all assets are ready for this revision.
  fs.writeFileSync(path.join(output,'revision.tmp'), version)
  fs.renameSync(path.join(output,'revision.tmp'),path.join(output,'revision.json'))
  if(version!==last)console.error('Piktjure web ready ·',stats.hash)
  last=version
})
