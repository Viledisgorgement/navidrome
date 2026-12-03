import React from 'react'
import { useRecordContext, useTranslate } from 'react-admin'
import { IconButton, Tooltip, Link } from '@material-ui/core'
import { ImLastfm2 } from 'react-icons/im'
import { SiBandcamp } from 'react-icons/si'
import MusicBrainz from '../icons/MusicBrainz'
import MetalArchives from '../icons/MetalArchives'
import { intersperse } from '../utils'
import config from '../config'
import useArtistLinks from '../artist/useArtistLinks'

const AlbumExternalLinks = (props) => {
  const { className } = props
  const translate = useTranslate()
  const record = useRecordContext(props)
  const extraLinks = useArtistLinks(record?.albumArtistId)
  let links = []

  const addLink = (url, title, icon) => {
    const translatedTitle = translate(title)
    const link = (
      <Link href={url} target="_blank" rel="noopener noreferrer">
        <Tooltip title={translatedTitle}>
          <IconButton size={'small'} aria-label={translatedTitle}>
            {icon}
          </IconButton>
        </Tooltip>
      </Link>
    )
    const id = links.length
    links.push(<span key={`link-${record.id}-${id}`}>{link}</span>)
  }

  if (config.lastFMEnabled) {
    addLink(
      `https://last.fm/music/${
        encodeURIComponent(record.albumArtist) +
        '/' +
        encodeURIComponent(record.name)
      }`,
      'message.openIn.lastfm',
      <ImLastfm2 className="lastfm-icon" />,
    )
  }

  extraLinks.metalArchives &&
    addLink(
      extraLinks.metalArchives,
      'message.openIn.metalArchives',
      <MetalArchives className="metalarchives-icon" />,
    )

  extraLinks.bandcamp &&
    addLink(
      extraLinks.bandcamp,
      'message.openIn.bandcamp',
      <SiBandcamp className="bandcamp-icon" />,
    )

  record.mbzAlbumId &&
    addLink(
      `https://musicbrainz.org/release/${record.mbzAlbumId}`,
      'message.openIn.musicbrainz',
      <MusicBrainz className="musicbrainz-icon" />,
    )

  return <div className={className}>{intersperse(links, ' ')}</div>
}

export default AlbumExternalLinks
