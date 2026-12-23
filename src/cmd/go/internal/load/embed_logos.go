// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import "maps"

func ResolvePackageEmbeds(p *Package) {
	if len(p.EmbedPatterns) == 0 {
		return
	}
	resolved := true
	for _, pattern := range p.EmbedPatterns {
		if _, ok := p.Internal.Embed[pattern]; !ok {
			resolved = false
			break
		}
	}
	if resolved {
		return
	}
	files, embeds, err := resolveEmbed(p.Dir, p.EmbedPatterns)
	if err != nil {
		p.Incomplete = true
		if p.Error == nil {
			p.Error = &PackageError{Err: err}
		}
		embedErr := err.(*EmbedError)
		p.Error.setPos(p.Internal.Build.EmbedPatternPos[embedErr.Pattern])
		return
	}
	if p.Internal.Embed == nil {
		p.Internal.Embed = embeds
	} else {
		maps.Copy(p.Internal.Embed, embeds)
	}
	p.EmbedFiles = append(files, p.EmbedFiles...)
}
