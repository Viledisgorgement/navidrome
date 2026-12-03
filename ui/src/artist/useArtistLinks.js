import { useEffect, useState } from 'react'
import { httpClient } from '../dataProvider'
import config from '../config'

// One request per artist per page load; the server caches lookups for days
const cache = new Map()

const fetchLinks = (artistId) => {
  if (!cache.has(artistId)) {
    cache.set(
      artistId,
      httpClient(`/api/artist/${artistId}/links`)
        .then((resp) => resp.json || {})
        .catch(() => {
          cache.delete(artistId)
          return {}
        }),
    )
  }
  return cache.get(artistId)
}

// Returns { metalArchives, bandcamp } for an artist; fields are only set
// when the artist actually has that page.
const useArtistLinks = (artistId) => {
  const [links, setLinks] = useState({})
  useEffect(() => {
    if (!artistId || !config.enableArtistLinks) {
      setLinks({})
      return
    }
    let active = true
    fetchLinks(artistId).then((l) => active && setLinks(l))
    return () => {
      active = false
    }
  }, [artistId])
  return links
}

export default useArtistLinks
