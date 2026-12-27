package gallery

// Use positive EXIF identification. A phone may expose only a model code,
// and manufacturers such as Sony and Samsung also make dedicated cameras.
// Keep these terms identical in the partial index and the search predicate.
const dedicatedCamera = `trim(camera) <> '' AND (
 upper(trim(make)) IN (
  'FUJIFILM','FUJI PHOTO FILM CO., LTD.','CANON','NIKON','NIKON CORPORATION',
  'RICOH','RICOH IMAGING COMPANY, LTD.','PENTAX','PENTAX CORPORATION',
  'LEICA CAMERA AG','LEICA','HASSELBLAD','SIGMA','SIGMA CORPORATION',
  'OLYMPUS','OLYMPUS CORPORATION','OLYMPUS IMAGING CORP.','OM DIGITAL SOLUTIONS',
  'KONICA MINOLTA PHOTO IMAGING, INC.','MINOLTA CO., LTD.','GOPRO','DJI'
 )
 OR (upper(trim(make)) IN ('SONY','SONY CORPORATION') AND
     upper(substr(trim(camera),1,4)) IN ('ILCE','ILCA','DSC-','SLT-','NEX-','DSLR','ZV-1','ZV-E','ILME'))
 OR (upper(trim(make)) GLOB 'SAMSUNG*' AND upper(trim(camera)) GLOB 'NX[0-9]*')
 OR (upper(trim(make)) GLOB 'PANASONIC*' AND upper(substr(trim(camera),1,3)) IN ('DMC','DC-'))
 OR (coalesce(trim(make),'')='' AND (
    upper(trim(camera)) GLOB 'X-T[0-9]*' OR upper(trim(camera)) GLOB 'CANON EOS *'
    OR upper(trim(camera)) GLOB 'NIKON *' OR upper(trim(camera)) GLOB 'ILCE-*'
    OR upper(trim(camera)) GLOB 'RICOH GR*' OR upper(trim(camera)) GLOB 'FUJIFILM *'))
)`
