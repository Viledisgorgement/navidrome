import React from 'react'
import SvgIcon from '@material-ui/core/SvgIcon'

// Simple "MA" badge for Encyclopaedia Metallum (it has no official icon)
const MetalArchives = (props) => (
  <SvgIcon viewBox="0 0 24 24" {...props}>
    <rect
      x="1.5"
      y="3.5"
      width="21"
      height="17"
      rx="2.5"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
    />
    <text
      x="12"
      y="16.2"
      textAnchor="middle"
      fontFamily="Georgia, 'Times New Roman', serif"
      fontWeight="900"
      fontSize="10.5"
      fill="currentColor"
    >
      MA
    </text>
  </SvgIcon>
)

export default MetalArchives
