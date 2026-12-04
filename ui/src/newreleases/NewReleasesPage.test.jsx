import React from 'react'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { Provider } from 'react-redux'
import { createStore, combineReducers } from 'redux'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, beforeEach, afterEach, expect, vi } from 'vitest'

import NewReleasesPage from './NewReleasesPage'
import { activityReducer } from '../reducers'
import { httpClient } from '../dataProvider'

const notify = vi.fn()

vi.mock('react-admin', () => ({
  useTranslate: () => (key) => key,
  useNotify: () => notify,
  // eslint-disable-next-line react/prop-types
  Link: ({ children }) => <span>{children}</span>,
}))

vi.mock('../common', () => ({
  Title: () => null,
}))

vi.mock('../dataProvider', () => ({
  httpClient: vi.fn(),
}))

const renderPage = () => {
  const store = createStore(combineReducers({ activity: activityReducer }))
  return render(
    <Provider store={store}>
      <MemoryRouter>
        <NewReleasesPage />
      </MemoryRouter>
    </Provider>,
  )
}

describe('<NewReleasesPage /> check now button', () => {
  let running

  beforeEach(() => {
    running = false
    notify.mockReset()
    httpClient.mockReset()
    httpClient.mockImplementation((url, options) => {
      if (url.includes('/alerts/check')) {
        if (options?.method === 'POST') {
          running = true
        }
        return Promise.resolve({ json: { running, lastNewAlerts: 0 } })
      }
      return Promise.resolve({ json: { alerts: [] } })
    })
  })

  afterEach(() => {
    localStorage.setItem('role', '')
  })

  it('is hidden from regular users', async () => {
    localStorage.setItem('role', 'regular')
    renderPage()
    await waitFor(() => screen.getByText('releaseAlerts.empty'))
    expect(screen.queryByText('newReleases.check.button')).toBeNull()
  })

  it('starts a check and shows it running', async () => {
    localStorage.setItem('role', 'admin')
    renderPage()
    const button = await waitFor(() => {
      const b = screen.getByRole('button', { name: /newReleases.check.button/ })
      expect(b.disabled).toBe(false)
      return b
    })
    fireEvent.click(button)
    await waitFor(() => screen.getByText('newReleases.check.running'))
    expect(
      screen.getByRole('button', { name: /newReleases.check.running/ })
        .disabled,
    ).toBe(true)
    expect(httpClient).toHaveBeenCalledWith('/api/community/alerts/check', {
      method: 'POST',
    })
  })
})
