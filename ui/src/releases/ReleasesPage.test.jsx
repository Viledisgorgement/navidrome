import React from 'react'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { describe, it, beforeEach, vi, expect } from 'vitest'

import ReleasesPage from './ReleasesPage'
import { httpClient } from '../dataProvider'

const getList = vi.fn()
// Stable like react-admin's: a new object per render would refetch forever
const dataProvider = { getList }

vi.mock('react-admin', () => ({
  useTranslate: () => (key, opts) =>
    opts && opts.genre ? `${key}:${opts.genre}` : key,
  useDataProvider: () => dataProvider,
  // eslint-disable-next-line react/prop-types
  Link: ({ children }) => <span>{children}</span>,
}))

vi.mock('../dataProvider', () => ({
  httpClient: vi.fn(),
}))

vi.mock('../common', () => ({ Title: () => null }))
vi.mock('../common/ShuffleAllButton', () => ({
  ShuffleAllButton: () => null,
}))
vi.mock('../subsonic', () => ({
  default: { getCoverArtUrl: () => '' },
}))

const albums = [
  {
    id: 'a1',
    name: 'Inner Gate',
    albumArtist: 'Funeral Dancer',
    maxYear: 2026,
  },
  { id: 'a2', name: 'Sidings', albumArtist: 'Craven Faults', maxYear: 2026 },
]

describe('<ReleasesPage /> genre filter', () => {
  beforeEach(() => {
    getList.mockReset()
    getList.mockImplementation((resource, params) => {
      if (params.filter.ext_genre) {
        return Promise.resolve({ data: [albums[0]], total: 1 })
      }
      return Promise.resolve({ data: albums, total: 2 })
    })
    httpClient.mockResolvedValue({
      json: {
        enabled: true,
        pending: 0,
        total: 2,
        genres: [
          { name: 'Atmospheric Black Metal', count: 1 },
          { name: 'Krautrock', count: 1 },
        ],
        albums: {
          a1: ['Atmospheric Black Metal'],
          a2: ['Krautrock'],
        },
      },
    })
  })

  it('shows looked-up genres and filters the year by the picked genre', async () => {
    render(<ReleasesPage />)
    await waitFor(() => screen.getByText('Krautrock'))
    expect(httpClient).toHaveBeenCalledWith(
      `/api/releases/genres?year=${new Date().getFullYear()}`,
    )

    fireEvent.mouseDown(screen.getByText('releases.allGenres'))
    fireEvent.click(await screen.findByText('Atmospheric Black Metal (1)'))

    await waitFor(() =>
      expect(getList).toHaveBeenLastCalledWith(
        'album',
        expect.objectContaining({
          filter: {
            release_year: new Date().getFullYear(),
            ext_genre: 'Atmospheric Black Metal',
          },
        }),
      ),
    )
    await waitFor(() => expect(screen.queryByText('Sidings')).toBeNull())
  })
})
