package cleaner

import (
	"context"
	"fmt"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func removePDFActiveContent(ctx context.Context, pdf *model.Context) error {
	if err := pdf.LocateNameTree("EmbeddedFiles", false); err != nil {
		return fmt.Errorf("locate embedded files: %w", err)
	}
	if pdf.Names["EmbeddedFiles"] != nil {
		if _, err := pdf.RemoveAttachments(ctx, nil); err != nil {
			return fmt.Errorf("remove embedded files: %w", err)
		}
	}
	if err := removePDFNameTree(pdf, "EmbeddedFiles"); err != nil {
		return fmt.Errorf("remove embedded files name tree: %w", err)
	}

	if err := pdf.LocateNameTree("JavaScript", false); err != nil {
		return fmt.Errorf("locate JavaScript name tree: %w", err)
	}
	if pdf.Names["JavaScript"] != nil {
		if err := pdf.XRefTable.RemoveNameTree(ctx, "JavaScript"); err != nil {
			return fmt.Errorf("remove JavaScript name tree: %w", err)
		}
	}
	if err := removePDFNameTree(pdf, "JavaScript"); err != nil {
		return fmt.Errorf("remove JavaScript name tree: %w", err)
	}

	return stripPDFObject(ctx, pdf, pdf.RootDict, make(map[types.IndirectRef]struct{}))
}

func removePDFNameTree(pdf *model.Context, name string) error {
	catalog, err := pdf.XRefTable.Catalog()
	if err != nil {
		return err
	}
	namesObject, found := catalog.Find("Names")
	if found {
		names, err := pdf.XRefTable.DereferenceDict(namesObject)
		if err != nil {
			return err
		}
		if names != nil {
			delete(names, name)
			if names.Len() == 0 {
				delete(catalog, "Names")
			}
		}
	}
	delete(pdf.Names, name)
	return nil
}

func stripPDFObject(ctx context.Context, pdf *model.Context, object types.Object, visited map[types.IndirectRef]struct{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	switch object := object.(type) {
	case types.IndirectRef:
		if _, seen := visited[object]; seen {
			return nil
		}
		visited[object] = struct{}{}
		dereferenced, err := pdf.Dereference(object)
		if err != nil {
			return fmt.Errorf("dereference object %d: %w", object.ObjectNumber.Value(), err)
		}
		return stripPDFObject(ctx, pdf, dereferenced, visited)
	case types.Dict:
		return stripPDFDict(ctx, pdf, object, visited)
	case types.Array:
		for _, element := range object {
			if err := stripPDFObject(ctx, pdf, element, visited); err != nil {
				return err
			}
		}
	case types.StreamDict:
		return stripPDFDict(ctx, pdf, object.Dict, visited)
	case *types.StreamDict:
		if object != nil {
			return stripPDFDict(ctx, pdf, object.Dict, visited)
		}
	case types.ObjectStreamDict:
		return stripPDFDict(ctx, pdf, object.Dict, visited)
	case *types.ObjectStreamDict:
		if object != nil {
			return stripPDFDict(ctx, pdf, object.Dict, visited)
		}
	}
	return nil
}

func stripPDFDict(ctx context.Context, pdf *model.Context, dict types.Dict, visited map[types.IndirectRef]struct{}) error {
	for key, value := range dict {
		decodedKey, err := types.DecodeName(key)
		if err != nil {
			return fmt.Errorf("decode PDF dictionary key %q: %w", key, err)
		}
		switch decodedKey {
		case "AA", "EmbeddedFiles", "JavaScript", "JS", "OpenAction":
			delete(dict, key)
			continue
		case "S":
			action, err := pdf.Dereference(value)
			if err != nil {
				return fmt.Errorf("dereference PDF action type: %w", err)
			}
			if name, ok := action.(types.Name); ok && name.Value() == "JavaScript" {
				delete(dict, key)
				continue
			}
		}
		if err := stripPDFObject(ctx, pdf, value, visited); err != nil {
			return err
		}
	}
	return nil
}
