// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

func ResolvePackageEmbeds(p *Package) {
	if len(p.EmbedPatterns) == 0 || p.Internal.Embed != nil {
		return
	}
	files, embeds, err := resolveEmbed(p.Dir, p.EmbedPatterns)
	p.EmbedFiles, p.Internal.Embed = files, embeds
	if err == nil {
		return
	}
	p.Incomplete = true
	if p.Error == nil {
		p.Error = &PackageError{Err: err}
	}
	embedErr := err.(*EmbedError)
	p.Error.setPos(p.Internal.Build.EmbedPatternPos[embedErr.Pattern])
}
