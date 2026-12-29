import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { describeError } from './readerShared'

describe('describeError', () => {
  it('says that the session has ended', () => {
    expect(describeError(new ApiError(401, 'unauthorized'), 'load the stream'))
      .toBe('Your session has ended. Sign in again.')
  })

  it('keeps other messages from the server', () => {
    expect(describeError(new ApiError(410, 'Refresh to continue.'), 'load the stream'))
      .toBe('Refresh to continue.')
  })
})
